/* ============================================================
   LYCEUM CONNECT — TASKS MODULE CONTROLLER
   Data sources, in order:
     1. Supabase session  → the live `tasks` table (create / complete /
        edit / delete write through to it).
     2. Go backend session (lc-token) → GET /api/tasks; create and
        complete write through (POST / PATCH). The API has no due-date,
        edit or delete fields yet, so those are kept as a per-device
        overlay in localStorage ('lc-task-meta').
     3. Neither → tasks the user created on this device (localStorage).
   Every source may be empty — render an empty state, never demo rows.
   ============================================================ */

'use strict';

const STORAGE_KEY = 'lc-tasks';
const META_KEY = 'lc-task-meta';

// ──────────────────────────────────────────────
// TASK STORE
// ──────────────────────────────────────────────
// liveSource: 'supabase' | 'backend' | null. When set, liveTasks holds the
// current list (source of truth, possibly empty); otherwise localStorage.
let liveSource = null;
let liveTasks = null;

function loadTasks() {
  if (liveSource) return liveTasks.map(t => ({ ...t }));
  try { return JSON.parse(localStorage.getItem(STORAGE_KEY) || '[]') || []; } catch (e) { return []; }
}

function loadMeta() {
  try { return JSON.parse(localStorage.getItem(META_KEY) || '{}') || {}; } catch (e) { return {}; }
}
function saveMeta(meta) { localStorage.setItem(META_KEY, JSON.stringify(meta)); }

function saveTasks(tasks) {
  if (liveSource === 'backend') {
    // Remember the fields the API doesn't store; mark removed tasks hidden.
    const meta = loadMeta();
    const keep = new Set(tasks.map(t => t.id));
    (liveTasks || []).forEach(t => { if (!keep.has(t.id)) meta[t.id] = { ...(meta[t.id] || {}), hidden: true }; });
    tasks.forEach(t => {
      meta[t.id] = { ...(meta[t.id] || {}), title: t.title, assignee: t.assignee, dueDate: t.dueDate,
        priority: t.priority, meetingTitle: t.meetingTitle, lastReminder: t.lastReminder };
    });
    saveMeta(meta);
    liveTasks = tasks;
  } else if (liveSource) {
    liveTasks = tasks;
  } else {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(tasks));
  }
}

// Backend priority (Low | Normal | High) ↔ UI priority (Low | Medium | High).
function fromApiPriority(p) { return { High: 'High', Normal: 'Medium', Low: 'Low' }[p] || 'Medium'; }
function toApiPriority(p) { return { High: 'High', Medium: 'Normal', Low: 'Low' }[p] || 'Normal'; }

function backendSession() { return !!(window.LC && LC.token && LC.token()); }

async function loadBackendTasks() {
  if (!backendSession() || !(await LC.health())) return false;
  let tasks;
  try { tasks = (await LC.get('/api/tasks')).tasks || []; } catch (e) { return false; }
  const meetings = {};
  try { ((await LC.get('/api/meetings')).meetings || []).forEach(m => { meetings[m.id] = m.title; }); } catch (e) {}
  const meta = loadMeta();
  liveTasks = tasks.filter(t => !(meta[t.id] && meta[t.id].hidden)).map(t => {
    const m = meta[t.id] || {};
    return {
      id: t.id,
      title: m.title || t.title,
      assignee: m.assignee || t.assignee_name || 'Unassigned',
      dueDate: m.dueDate || (t.due_date ? new Date(t.due_date).toISOString().slice(0, 10) : ''),
      priority: m.priority || fromApiPriority(t.priority),
      completed: t.status === 'done',
      meetingTitle: m.meetingTitle || meetings[t.source_meeting_id] || (t.source_meeting_id ? 'Meeting' : 'Manual Task'),
      lastReminder: m.lastReminder,
      dateCreated: t.created_at ? new Date(t.created_at).toLocaleDateString('en-US') : ''
    };
  });
  liveSource = 'backend';
  return true;
}

// (Re)load the live source. Reminder stamps are UI-only (no column) — keep them.
async function loadLiveTasks() {
  if (window.LCData) {
    try {
      const d = await window.LCData.tasks();
      if (d.source === 'supabase') {
        const stamps = new Map((liveTasks || []).map(t => [t.id, t.lastReminder]));
        liveTasks = d.rows.slice().reverse().map(t => (stamps.get(t.id) ? { ...t, lastReminder: stamps.get(t.id) } : t));
        liveSource = 'supabase';
        return;
      }
    } catch (e) { /* fall through to the backend */ }
  }
  await loadBackendTasks();
}

// App task (camelCase) → Supabase `tasks` row (snake_case).
function toTaskRow(t) {
  return {
    id: t.id,
    title: t.title,
    assignee: t.assignee,
    due_date: t.dueDate || null,
    priority: t.priority,
    completed: !!t.completed,
    meeting_title: t.meetingTitle || null
  };
}

// data.js has no delete helper. RLS skips rows silently, so ask for the
// deleted id back and treat "nothing deleted" as a failure.
async function deleteLiveTask(id) {
  const sb = await window.LCSupabaseReady;
  if (!sb) return { error: { message: 'Supabase is unavailable.' } };
  const res = await sb.from('tasks').delete().eq('id', id).select('id');
  if (!res.error && !(res.data || []).length) return { error: { message: 'Task not found or not permitted.' } };
  return res;
}

// Await a live write; on failure tell the user and resync from the source.
// Resolves to the write's result (truthy) or false.
async function syncLive(request, failTitle) {
  let error = null, result = null;
  try { result = await request; error = result && result.error; } catch (e) { error = e; }
  if (!error) return result || true;
  console.warn('[tasks] live write failed:', error.message || error);
  showToast(failTitle, escHtml(error.message || 'Could not reach the server.'), 'error');
  await loadLiveTasks();
  renderTasksList();
  populateMeetingFilters();
  return false;
}

// Task text is user-entered (and shared when live) — escape before innerHTML.
function escHtml(s) {
  return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;')
    .replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&#39;');
}
// A value as a quoted JS string argument inside an inline on* attribute.
function jsArg(s) { return escHtml(JSON.stringify(String(s))); }

// Who a reminder is addressed to. No invented addresses: an assignee typed
// as an email / @handle is used as-is, otherwise the name.
function reminderRecipient(assignee, channel) {
  const a = String(assignee || '').trim();
  if (channel === 'email' && /\S+@\S+\.\S+/.test(a)) return a;
  if (channel === 'telegram' && /^@\w+/.test(a)) return a;
  return a || 'Unassigned';
}

console.log('Lyceum Connect: tasks.js loaded');

async function initTasksModule() {
  console.log('Lyceum Connect: Initializing tasks module...');
  await loadLiveTasks();
  renderTasksList();
  populateMeetingFilters();
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', initTasksModule);
} else {
  initTasksModule();
}

// ──────────────────────────────────────────────
// AI OUTCOME PREDICTION ENGINE
// ──────────────────────────────────────────────
function predictTaskOutcome(task) {
  if (task.completed) {
    return { label: 'Completed', icon: '✅', color: '#059669', bg: '#D1FAE5', confidence: 100, reason: 'Task has been marked complete.' };
  }

  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const due = new Date(task.dueDate);
  // Live rows may have no due date (nullable column) — don't compute NaN / 1970 dates.
  if (!task.dueDate || isNaN(due)) {
    return { label: 'No Due Date', icon: '📅', color: '#64748B', bg: '#F1F5F9', confidence: 50, reason: 'Set a due date to get an outcome prediction.' };
  }
  due.setHours(0, 0, 0, 0);
  const daysLeft = Math.ceil((due - today) / (1000 * 60 * 60 * 24));
  const hasReminder = !!task.lastReminder;

  if (daysLeft < 0) {
    return { label: 'Overdue', icon: '🚨', color: '#DC2626', bg: '#FEE2E2', confidence: 95, reason: `Past due by ${Math.abs(daysLeft)} day${Math.abs(daysLeft) > 1 ? 's' : ''}. Immediate action required.` };
  }

  if (task.priority === 'High' && daysLeft <= 2) {
    return { label: 'Critical Risk', icon: '🔴', color: '#B91C1C', bg: '#FEE2E2', confidence: 88, reason: `High priority with only ${daysLeft} day${daysLeft !== 1 ? 's' : ''} remaining.` };
  }

  if (task.priority === 'High' && daysLeft <= 5 && !hasReminder) {
    return { label: 'At Risk', icon: '⚠️', color: '#D97706', bg: '#FEF3C7', confidence: 74, reason: `High priority task due in ${daysLeft} days with no reminders sent yet.` };
  }

  if (task.priority === 'Medium' && daysLeft <= 3) {
    return { label: 'At Risk', icon: '⚠️', color: '#D97706', bg: '#FEF3C7', confidence: 68, reason: `Due in ${daysLeft} day${daysLeft !== 1 ? 's' : ''}. Consider escalating priority.` };
  }

  if (daysLeft <= 1) {
    return { label: 'Due Soon', icon: '⏰', color: '#EA580C', bg: '#FFEDD5', confidence: 80, reason: 'Due today or tomorrow — take action now.' };
  }

  if (daysLeft <= 5 && hasReminder) {
    return { label: 'On Track', icon: '🟢', color: '#059669', bg: '#D1FAE5', confidence: 82, reason: `Reminder sent, ${daysLeft} days remaining. Good progress expected.` };
  }

  if (daysLeft <= 7) {
    return { label: 'Monitor', icon: '👁️', color: '#2563EB', bg: '#EFF6FF', confidence: 71, reason: `${daysLeft} days left. Watch progress closely.` };
  }

  return { label: 'On Track', icon: '🟢', color: '#059669', bg: '#D1FAE5', confidence: 90, reason: `${daysLeft} days remaining. Well within deadline.` };
}

// Render tasks list & statistics
window.renderTasksList = function renderTasksList() {
  const container = document.getElementById('tasksContainer');
  if (!container) return;

  const tasks = loadTasks();

  // Update Stats Banner
  updateMetricsBanner(tasks);

  // Friendly empty state (e.g. a signed-in user whose live tasks table is empty)
  if (tasks.length === 0) {
    container.innerHTML = `
      <div style="text-align:center; padding:var(--space-8); background:var(--bg-secondary); border:1px dashed var(--border); border-radius:var(--radius-lg); color:var(--text-tertiary)">
        <div style="font-size:28px; margin-bottom:6px">📋</div>
        <div style="font-weight:700; font-size:15px; color:var(--text-primary); margin-bottom:4px">No tasks yet</div>
        <div style="font-size:13px">Click <b>➕ Add Task</b> to create your first action item.</div>
      </div>
    `;
    return;
  }

  // Get filter inputs
  const searchVal = document.getElementById('taskSearchInput')?.value.toLowerCase().trim() || '';
  const statusVal = document.getElementById('taskFilterStatus')?.value || 'all';
  const priorityVal = document.getElementById('taskFilterPriority')?.value || 'all';
  const meetingVal = document.getElementById('taskFilterMeeting')?.value || 'all';

  // Apply filters
  const filtered = tasks.filter(task => {
    const matchesSearch = !searchVal ||
      (task.title || '').toLowerCase().includes(searchVal) ||
      (task.assignee || '').toLowerCase().includes(searchVal) ||
      (task.meetingTitle || '').toLowerCase().includes(searchVal);

    const matchesStatus = statusVal === 'all' ||
      (statusVal === 'active' && !task.completed) ||
      (statusVal === 'completed' && task.completed);

    const matchesPriority = priorityVal === 'all' || task.priority === priorityVal;

    const matchesMeeting = meetingVal === 'all' || task.meetingTitle === meetingVal;

    return matchesSearch && matchesStatus && matchesPriority && matchesMeeting;
  });

  if (filtered.length === 0) {
    container.innerHTML = `
      <div style="text-align:center; padding:var(--space-8); background:var(--bg-secondary); border:1px dashed var(--border); border-radius:var(--radius-lg); color:var(--text-tertiary)">
        📋 No action tasks match your search filters.
      </div>
    `;
    return;
  }

  // AI Insights summary panel
  const allActive = filtered.filter(t => !t.completed);
  const atRisk = allActive.filter(t => ['At Risk','Critical Risk','Overdue','Due Soon'].includes(predictTaskOutcome(t).label));
  const onTrack = allActive.filter(t => ['On Track'].includes(predictTaskOutcome(t).label));
  const aiInsightsHtml = `
    <div style="background:linear-gradient(135deg,#EFF6FF,#F0FDF4); border:1px solid #BFDBFE; border-radius:var(--radius-lg); padding:14px 18px; margin-bottom:16px; display:flex; align-items:center; gap:16px; flex-wrap:wrap">
      <div style="display:flex; align-items:center; gap:8px; flex-shrink:0">
        <span style="font-size:20px">🤖</span>
        <div>
          <div style="font-size:12px; font-weight:800; color:#1D4ED8; text-transform:uppercase; letter-spacing:0.05em">AI Outcome Prediction</div>
          <div style="font-size:11px; color:#3B82F6; font-weight:500">Analysing ${allActive.length} active task${allActive.length !== 1 ? 's' : ''}</div>
        </div>
      </div>
      <div style="display:flex; gap:10px; flex-wrap:wrap; flex:1">
        <div style="background:#D1FAE5; border:1px solid #6EE7B7; border-radius:8px; padding:6px 12px; text-align:center; min-width:80px">
          <div style="font-size:18px; font-weight:800; color:#059669">${onTrack.length}</div>
          <div style="font-size:10px; font-weight:700; color:#065F46">On Track</div>
        </div>
        <div style="background:#FEF3C7; border:1px solid #FCD34D; border-radius:8px; padding:6px 12px; text-align:center; min-width:80px">
          <div style="font-size:18px; font-weight:800; color:#D97706">${atRisk.length}</div>
          <div style="font-size:10px; font-weight:700; color:#92400E">Needs Attention</div>
        </div>
        <div style="background:#EFF6FF; border:1px solid #BFDBFE; border-radius:8px; padding:6px 12px; text-align:center; min-width:80px">
          <div style="font-size:18px; font-weight:800; color:#2563EB">${filtered.filter(t=>t.completed).length}</div>
          <div style="font-size:10px; font-weight:700; color:#1E40AF">Completed</div>
        </div>
      </div>
      <div style="font-size:11.5px; color:#374151; background:rgba(255,255,255,0.7); border-radius:6px; padding:6px 10px; max-width:280px; line-height:1.4">
        💡 ${atRisk.length > 0 ? `<b>${atRisk.length} task${atRisk.length>1?'s':''}</b> need immediate attention. Send reminders or reassign to avoid delays.` : allActive.length === 0 ? `No active tasks right now — nothing needs attention.` : `All active tasks appear to be progressing well. Keep monitoring due dates.`}
      </div>
    </div>
  `;

  container.innerHTML = aiInsightsHtml + filtered.map(task => {
    const priorityClass = task.priority === 'High' ? 'badge-red' : task.priority === 'Medium' ? 'badge-amber' : 'badge-gray';
    const textStyle = task.completed ? 'text-decoration: line-through; color: var(--text-tertiary); font-style: italic' : 'color: var(--text-primary)';
    const prediction = predictTaskOutcome(task);


    let reminderText = '';
    if (task.lastReminder) {
      reminderText = `<span>•</span><span style="color:var(--primary); font-weight:500; display:inline-flex; align-items:center; gap:3px" title="Sent to ${escHtml(task.lastReminder.recipient)}">🔔 Last reminder: ${escHtml(task.lastReminder.type)} (${escHtml(task.lastReminder.time)})</span>`;
    }

    return `
      <div style="background:var(--bg-secondary); border:1px solid var(--border); border-left:3px solid ${prediction.color}; border-radius:var(--radius-md); padding:14px var(--space-4); display:flex; align-items:center; justify-content:space-between; gap:16px">
        <div style="display:flex; align-items:center; gap:var(--space-3); flex:1">
          <input type="checkbox" data-requires="tasks.update" ${task.completed ? 'checked' : ''} onclick="toggleTaskStatus(${jsArg(task.id)})" style="width:18px; height:18px; cursor:pointer; accent-color:var(--primary)">
          <div style="flex:1">
            <div style="font-weight:600; font-size:14px; ${textStyle}">${escHtml(task.title)}</div>
            <div style="font-size:11.5px; color:var(--text-secondary); margin-top:2px; display:flex; align-items:center; gap:8px; flex-wrap:wrap">
              <span>👤 Assignee: <b>${escHtml(task.assignee || 'Unassigned')}</b></span>
              <span>•</span>
              <span>📅 Due: <b>${escHtml(task.dueDate || '—')}</b></span>
              <span>•</span>
              <span>🔗 <b>${escHtml(task.meetingTitle || 'Manual Task')}</b></span>
              ${reminderText}
            </div>
            <!-- AI Prediction Row -->
            <div style="margin-top:6px; display:inline-flex; align-items:center; gap:6px; background:${prediction.bg}; border:1px solid ${prediction.color}33; border-radius:20px; padding:3px 10px">
              <span style="font-size:12px">${prediction.icon}</span>
              <span style="font-size:11px; font-weight:700; color:${prediction.color}">AI: ${prediction.label}</span>
              <span style="font-size:10px; color:${prediction.color}; opacity:0.8">${prediction.confidence}% confidence</span>
              <span style="font-size:10px; color:var(--text-tertiary); margin-left:2px" title="${prediction.reason}">ℹ️</span>
            </div>
          </div>
        </div>

        <div style="display:flex; align-items:center; gap:var(--space-3)">
          <span class="badge ${priorityClass}" style="font-size:10px; font-weight:700">${escHtml(task.priority)}</span>

          <div style="position:relative; display:inline-block">
            <button class="btn btn-outline btn-sm btn-icon" data-requires="tasks.update" data-remind-btn="${escHtml(task.id)}" onclick="toggleReminderMenu(${jsArg(task.id)}, event)" style="gap:4px; font-size:11.5px; padding:4px 10px; height:28px" title="Send Reminder" ${task.completed ? 'disabled' : ''}>
              🔔 Remind
            </button>
            <div id="reminder-menu-${escHtml(task.id)}" class="reminder-dropdown-menu">
              <button class="reminder-dropdown-item" onclick="sendReminder(${jsArg(task.id)}, 'email')">📧 Email Notification</button>
              <button class="reminder-dropdown-item" onclick="sendReminder(${jsArg(task.id)}, 'telegram')">💬 Telegram Message</button>
            </div>
          </div>

          <button class="btn btn-ghost btn-sm btn-icon" data-requires="tasks.update" onclick="openEditModal(${jsArg(task.id)})" style="padding:4px 8px" title="Edit Task">✏️</button>
          <button class="btn btn-ghost btn-sm btn-icon" data-requires="tasks.delete" onclick="deleteTaskItem(${jsArg(task.id)})" style="color:var(--error); padding:4px 8px" title="Delete Task">🗑️</button>
        </div>
      </div>
    `;
  }).join('');
};

// Update Stats counters banner
function updateMetricsBanner(tasks) {
  const totalEl = document.getElementById('statsTotal');
  const activeEl = document.getElementById('statsActive');
  const highEl = document.getElementById('statsHigh');
  const completedEl = document.getElementById('statsCompleted');

  if (totalEl) totalEl.textContent = tasks.length;
  if (activeEl) activeEl.textContent = tasks.filter(t => !t.completed).length;
  if (highEl) highEl.textContent = tasks.filter(t => t.priority === 'High' && !t.completed).length;
  if (completedEl) completedEl.textContent = tasks.filter(t => t.completed).length;
}

// Populate Meeting filters list dynamically
function populateMeetingFilters() {
  const select = document.getElementById('taskFilterMeeting');
  if (!select) return;

  const tasks = loadTasks();
  const meetings = [...new Set(tasks.map(t => t.meetingTitle))].filter(Boolean);

  select.innerHTML = '<option value="all">All Meeting Origins</option>' +
    meetings.map(m => `<option value="${escHtml(m)}">${escHtml(m)}</option>`).join('');
}

// Toggle task status
window.toggleTaskStatus = function (id) {
  let tasks = loadTasks();
  let changed = null;
  tasks = tasks.map(t => {
    if (t.id === id) {
      t.completed = !t.completed;
      changed = t;
    }
    return t;
  });
  saveTasks(tasks);
  renderTasksList();
  if (liveSource === 'supabase' && changed) {
    syncLive(window.LCData.update('tasks', id, { completed: changed.completed }), 'Task Not Updated');
  } else if (liveSource === 'backend' && changed) {
    syncLive(LC.patch('/api/tasks/' + encodeURIComponent(id), { status: changed.completed ? 'done' : 'todo' }), 'Task Not Updated');
  }
};

// Delete task
window.deleteTaskItem = async function (id) {
  if (confirm('Are you sure you want to delete this action task?')) {
    if (liveSource === 'supabase' && !(await syncLive(deleteLiveTask(id), 'Task Not Deleted'))) return;
    // Backend: the API has no delete yet — saveTasks() hides it on this device.
    let tasks = loadTasks();
    tasks = tasks.filter(t => t.id !== id);
    saveTasks(tasks);
    renderTasksList();
    populateMeetingFilters();
    showToast('Task Deleted', 'Action item removed successfully.', 'info');
  }
};

// Toggle dropdown popovers
window.toggleReminderMenu = function (taskId, event) {
  event.stopPropagation();

  // Close any other open dropdowns
  document.querySelectorAll('.reminder-dropdown-menu').forEach(menu => {
    if (menu.id !== `reminder-menu-${taskId}`) {
      menu.classList.remove('show');
    }
  });

  const menu = document.getElementById(`reminder-menu-${taskId}`);
  if (menu) {
    menu.classList.toggle('show');
  }
};

// Global click dismisses open menus
document.addEventListener('click', function () {
  document.querySelectorAll('.reminder-dropdown-menu').forEach(menu => {
    menu.classList.remove('show');
  });
});

// Dispatch simulated notifications
window.sendReminder = function (taskId, channel) {
  let tasks = loadTasks();
  const taskIndex = tasks.findIndex(t => t.id === taskId);
  if (taskIndex === -1) return;
  const task = tasks[taskIndex];

  // Visual button spinner loading state
  const remindBtn = document.querySelector(`[data-remind-btn="${CSS.escape(taskId)}"]`);
  if (remindBtn) {
    remindBtn.disabled = true;
    remindBtn.innerHTML = `⌛ Sending...`;
  }

  setTimeout(() => {
    const contactInfo = { email: reminderRecipient(task.assignee, 'email'), telegram: reminderRecipient(task.assignee, 'telegram') };

    const now = new Date();
    const timeStr = now.toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit' }) + ' ' + now.toLocaleDateString('en-US', { day: '2-digit', month: 'short' });

    // Update metadata logs
    task.lastReminder = {
      type: channel === 'email' ? 'Email' : 'Telegram',
      time: timeStr,
      recipient: channel === 'email' ? contactInfo.email : contactInfo.telegram
    };

    tasks[taskIndex] = task;
    saveTasks(tasks);

    // Success dispatch alerts payload
    if (channel === 'email') {
      showToast(
        `📧 Email Sent to ${escHtml(task.assignee)}`,
        `<b>To:</b> ${escHtml(contactInfo.email)}<br><b>Subject:</b> Task Reminder: ${escHtml(task.title)}<br><b>Content:</b> Please complete by ${escHtml(task.dueDate)}.`,
        'success'
      );
    } else {
      showToast(
        `💬 Telegram Sent to ${escHtml(task.assignee)}`,
        `<b>Recipient:</b> ${escHtml(contactInfo.telegram)}<br><b>Content:</b> 🔔 Reminder: "${escHtml(task.title)}" is due by ${escHtml(task.dueDate)}. Please check status.`,
        'success'
      );
    }

    renderTasksList();
  }, 1200);
};

// Edit modal actions
window.openEditModal = function (taskId) {
  const tasks = loadTasks();
  const task = tasks.find(t => t.id === taskId);
  if (!task) return;

  document.getElementById('editTaskId').value = task.id;
  document.getElementById('editTaskTitle').value = task.title || '';
  document.getElementById('editTaskAssignee').value = task.assignee || '';
  document.getElementById('editTaskDueDate').value = task.dueDate || '';
  document.getElementById('editTaskPriority').value = task.priority || 'Medium';

  openModal('editTaskModal');
};

window.saveTaskEdit = async function () {
  const id = document.getElementById('editTaskId').value;
  const title = document.getElementById('editTaskTitle').value.trim();
  const assignee = document.getElementById('editTaskAssignee').value.trim();
  const dueDate = document.getElementById('editTaskDueDate').value;
  const priority = document.getElementById('editTaskPriority').value;

  if (!title || !assignee || !dueDate) {
    showToast('Invalid Fields', 'All form inputs are required.', 'error');
    return;
  }

  if (liveSource === 'supabase' && !(await syncLive(window.LCData.update('tasks', id, { title, assignee, due_date: dueDate, priority }), 'Task Not Saved'))) return;
  // Backend: the API has no edit yet — saveTasks() keeps the edit on this device.

  let tasks = loadTasks();
  const idx = tasks.findIndex(t => t.id === id);
  if (idx !== -1) {
    tasks[idx].title = title;
    tasks[idx].assignee = assignee;
    tasks[idx].dueDate = dueDate;
    tasks[idx].priority = priority;

    saveTasks(tasks);
    closeModal('editTaskModal');
    showToast('Task Saved', 'Action details updated successfully.', 'success');
    renderTasksList();
  }
};

// Create manual tasks actions
window.openCreateModal = function () {
  document.getElementById('createTaskTitle').value = '';
  document.getElementById('createTaskAssignee').value = '';
  document.getElementById('createTaskOrigin').value = 'Manual Task Creation';

  // Set default due date: 3 days from now
  const defaultDate = new Date();
  defaultDate.setDate(defaultDate.getDate() + 3);
  document.getElementById('createTaskDueDate').value = defaultDate.toISOString().split('T')[0];

  openModal('createTaskModal');
};

window.createTaskManually = async function () {
  const title = document.getElementById('createTaskTitle').value.trim();
  const assignee = document.getElementById('createTaskAssignee').value.trim();
  const dueDate = document.getElementById('createTaskDueDate').value;
  const priority = document.getElementById('createTaskPriority').value;
  const origin = document.getElementById('createTaskOrigin').value.trim() || 'Manual Task';

  if (!title || !assignee || !dueDate) {
    showToast('Invalid Fields', 'Description, Assignee and Due Date are required.', 'error');
    return;
  }

  const newTask = {
    id: 'TSK-' + Date.now() + '-' + Math.floor(Math.random() * 1000),
    title: title,
    assignee: assignee,
    dueDate: dueDate,
    priority: priority,
    completed: false,
    meetingTitle: origin,
    dateCreated: new Date().toLocaleDateString('en-US')
  };

  if (liveSource === 'supabase' && !(await syncLive(window.LCData.createTask(toTaskRow(newTask)), 'Task Not Created'))) return;
  if (liveSource === 'backend') {
    const created = await syncLive(LC.post('/api/tasks', { title: title, priority: toApiPriority(priority), assignee: assignee }), 'Task Not Created');
    if (!created) return;
    if (created.id) newTask.id = created.id;   // due date / origin kept in the device overlay
  }

  let tasks = loadTasks();
  tasks.unshift(newTask);
  saveTasks(tasks);

  closeModal('createTaskModal');
  showToast('Task Created', `"${escHtml(title)}" has been added to your tracker.`, 'success');

  renderTasksList();
  populateMeetingFilters();
};

// Bulk reminders dispatcher for all active tasks
window.dispatchBulkReminders = function () {
  let tasks = loadTasks();
  const activeTasks = tasks.filter(t => !t.completed);

  if (activeTasks.length === 0) {
    showToast('No Active Tasks', 'There are no active tasks to send reminders for.', 'warning');
    return;
  }

  const btn = document.getElementById('bulkRemindBtn');
  if (btn) {
    btn.disabled = true;
    btn.innerHTML = `⌛ Dispatching...`;
  }

  setTimeout(() => {
    const now = new Date();
    const timeStr = now.toLocaleTimeString('en-US', { hour: '2-digit', minute: '2-digit' }) + ' ' + now.toLocaleDateString('en-US', { day: '2-digit', month: 'short' });

    const notifiedUsers = [];

    tasks = tasks.map(task => {
      if (!task.completed) {
        const contactInfo = { email: reminderRecipient(task.assignee, 'email'), telegram: reminderRecipient(task.assignee, 'telegram') };

        task.lastReminder = {
          type: 'Email + Telegram',
          time: timeStr,
          recipient: `${contactInfo.email} / ${contactInfo.telegram}`
        };

        if (!notifiedUsers.includes(task.assignee)) {
          notifiedUsers.push(task.assignee);
        }
      }
      return task;
    });

    saveTasks(tasks);

    if (btn) {
      btn.disabled = false;
      btn.innerHTML = `🔔 Send Reminders`;
    }

    showToast(
      `🔔 Bulk Reminders Dispatched!`,
      `Simulated Email & Telegram reminders successfully sent to: <b>${escHtml(notifiedUsers.join(', '))}</b> regarding <b>${activeTasks.length}</b> active action items.`,
      'success'
    );

    renderTasksList();
  }, 1500);
};

// Toggle Scheduled Auto Reminders
window.toggleAutoReminders = function () {
  const isChecked = document.getElementById('autoRemindToggle')?.checked;
  if (isChecked) {
    showToast('Auto-Reminders Active', 'Simulated background scheduler will auto-remind owners before due dates.', 'success');
  } else {
    showToast('Auto-Reminders Paused', 'Automated schedule reminders have been disabled.', 'warning');
  }
};

