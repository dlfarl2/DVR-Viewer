// Checks the page's scripts (loaded as plain scripts, so they share one global scope) for a
// function or top-level const/let defined in more than one of them: the later one would
// silently replace the earlier. Run: node dev/check-web.js
'use strict';
const fs = require('fs'), path = require('path');
const web = path.join(__dirname, '..', 'dvr', 'web');
const html = fs.readFileSync(path.join(web, 'index.html'), 'utf8');
const files = [...html.matchAll(/<script src="([^"]+)"/g)].map((m) => m[1]).filter((f) => !f.startsWith('i18n/') && !/leaflet|jmuxer/.test(f));
const seen = new Map();
let bad = 0;
for (const f of files) {
  const src = fs.readFileSync(path.join(web, f), 'utf8');
  for (const m of src.matchAll(/^(?:async\s+)?function\s+(\w+)|^(?:const|let|var|class)\s+(\w+)/gm)) {
    const name = m[1] || m[2];
    if (seen.has(name) && seen.get(name) !== f) { bad++; console.log(`${name} is defined in both ${seen.get(name)} and ${f}`); }
    else seen.set(name, f);
  }
}
console.log(bad ? `${bad} problem(s)` : `OK: ${files.length} scripts, ${seen.size} top-level names, no clashes`);
process.exit(bad ? 1 : 0);
