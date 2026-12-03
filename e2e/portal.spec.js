// @ts-check
const { test, expect } = require('@playwright/test');

const API = 'http://localhost:8190';

// Signs in through the backend's development login and makes every page in
// this test use the e2e backend.
async function signIn(page, request, email = 'admin@ci.test') {
  const r = await request.post(API + '/api/auth/dev-login', { data: { email } });
  expect(r.ok(), 'dev login').toBeTruthy();
  const { token } = await r.json();
  await page.addInitScript(([api, tok]) => {
    window.LC_API_BASE = api;
    localStorage.setItem('lc-token', tok);
    localStorage.setItem('lc-auth-session', 'true');
  }, [API, token]);
  return token;
}

test('signed-out visitors are sent to the login page', async ({ page }) => {
  await page.goto('/index.html');
  await expect(page).toHaveURL(/login(\.html)?$/);
});

test('administrators see the admin tools in the sidebar', async ({ page, request }) => {
  await signIn(page, request);
  await page.goto('/index.html');
  const nav = page.locator('.sidebar-nav .nav-item-text');
  await expect(nav.filter({ hasText: 'Access Control' })).toBeVisible();
  await expect(nav.filter({ hasText: /^Service Catalog$/ })).toHaveCount(2); // requester + admin
});

test('the service catalog lists every category', async ({ page, request }) => {
  await signIn(page, request);
  await page.goto('/service-catalog.html');
  for (const name of ['Human Resources', 'Information Technology', 'Facility Management', 'Administration']) {
    await expect(page.locator('main').getByText(name, { exact: true }).filter({ visible: true }).first()).toBeVisible();
  }
});

test('a request gets a category reference number and appears in My Requests', async ({ page, request }) => {
  const token = await signIn(page, request);
  const r = await request.post(API + '/api/requests', {
    headers: { Authorization: 'Bearer ' + token },
    data: { service_id: 'it-support', answers: { issue_category: 'hardware', impact: 'single_user', urgency: 'low', location: 'hq', description: 'E2E: laptop will not start' } },
  });
  expect(r.status(), await r.text()).toBe(201);
  const { ref } = await r.json();
  expect(ref).toMatch(/^IT-\d{4}-\d{6}$/);
  await page.goto('/request-tracking.html');
  await expect(page.getByText(ref).first()).toBeVisible();
});

test('the admin pages load', async ({ page, request }) => {
  await signIn(page, request);
  await page.goto('/access-admin.html');
  await expect(page.getByRole('heading', { name: 'Access Control' })).toBeVisible();
  await page.getByRole('tab', { name: 'Accounts' }).click();
  await expect(page.locator('main').getByText('admin@ci.test').filter({ visible: true }).first()).toBeVisible();
  await page.goto('/catalog-admin.html');
  await expect(page.getByText('Software Installation Request').first()).toBeVisible();
});

test('document tools merge two PDFs in the browser', async ({ page, request }) => {
  await signIn(page, request);
  await page.goto('/document-tools.html');
  await page.waitForFunction(() => !!(window.PDFLib && window.JSZip));
  await page.locator('.tool-card[data-tool="merge"]').click();
  const meta = await page.evaluate(async () => {
    async function pdf(name, pages) {
      const d = await PDFLib.PDFDocument.create();
      for (let i = 0; i < pages; i++) d.addPage([300, 300]);
      return new File([await d.save()], name, { type: 'application/pdf' });
    }
    const dt = new DataTransfer();
    dt.items.add(await pdf('a.pdf', 2));
    dt.items.add(await pdf('b.pdf', 1));
    document.getElementById('dropzone').dispatchEvent(new DragEvent('drop', { dataTransfer: dt, bubbles: true }));
    document.getElementById('convertBtn').click();
    for (let i = 0; i < 50 && document.getElementById('resultPanel').style.display !== 'block'; i++) await new Promise(r => setTimeout(r, 200));
    return document.getElementById('resultName').textContent + ' ' + document.getElementById('resultMeta').textContent;
  });
  expect(meta).toContain('merged.pdf');
});

test('core pages load without script errors', async ({ page, request }) => {
  await signIn(page, request);
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  for (const p of ['index.html', 'service-catalog.html', 'request-tracking.html', 'knowledge-center.html', 'document-tools.html',
                   'employee-directory.html', 'tasks.html', 'announcements.html', 'dashboards.html', 'profile.html', 'access-admin.html', 'catalog-admin.html']) {
    await page.goto('/' + p);
    await page.waitForLoadState('networkidle').catch(() => {});
  }
  expect(errors, errors.join('\n')).toEqual([]);
});
