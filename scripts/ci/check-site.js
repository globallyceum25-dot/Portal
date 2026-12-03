// Static checks for the portal's pages: every JS file parses, every local
// script/stylesheet/image/link a page references exists, and the deployable
// build (dist/) contains only the site.
//   node scripts/ci/check-site.js            check sources
//   node scripts/ci/check-site.js --dist     also check dist/ after `npm run build`
const fs = require('fs');
const path = require('path');
const { execFileSync } = require('child_process');

const root = path.resolve(__dirname, '..', '..');
let failed = 0;
const fail = (msg) => { failed++; console.log('::error::' + msg); };

// 1. JavaScript parses.
const jsFiles = ['sw.js', ...fs.readdirSync(path.join(root, 'js')).filter((f) => f.endsWith('.js')).map((f) => 'js/' + f)];
for (const f of jsFiles) {
  try { execFileSync(process.execPath, ['--check', path.join(root, f)], { stdio: 'pipe' }); }
  catch (e) { fail(`${f} does not parse: ${String(e.stderr).split('\n').slice(0, 4).join(' ')}`); }
}

// 2. Local references in pages exist.
const pages = fs.readdirSync(root).filter((f) => f.endsWith('.html'));
const refRe = /\b(?:src|href)\s*=\s*["']([^"'#?]+)(?:[?#][^"']*)?["']/gi;
for (const page of pages) {
  const html = fs.readFileSync(path.join(root, page), 'utf8');
  let m;
  while ((m = refRe.exec(html))) {
    const ref = m[1].trim();
    if (!ref || /^(https?:|mailto:|tel:|javascript:|data:|blob:|\/\/|\$\{|'|\+)/i.test(ref) || ref.includes('${') || ref.includes("' +")) continue;
    const target = path.join(root, ref.replace(/^\//, ''));
    if (!fs.existsSync(target)) fail(`${page} references ${ref}, which does not exist`);
  }
}

// 3. The build only ships the site.
if (process.argv.includes('--dist')) {
  const dist = path.join(root, 'dist');
  if (!fs.existsSync(path.join(dist, 'index.html'))) fail('dist/index.html missing: run npm run build first');
  for (const f of ['sw.js', 'manifest.webmanifest', 'login.html', 'js/api.js']) {
    if (!fs.existsSync(path.join(dist, f))) fail(`dist/${f} missing`);
  }
  for (const f of ['backend', 'supabase', '.github', 'docs', 'scripts', 'e2e', 'package.json', 'wrangler.jsonc', '.dev.vars']) {
    if (fs.existsSync(path.join(dist, f))) fail(`dist/${f} must not be deployed`);
  }
}

console.log(`${jsFiles.length} scripts, ${pages.length} pages checked — ${failed ? failed + ' problem(s)' : 'all good'}`);
process.exit(failed ? 1 : 0);
