import * as fs from 'node:fs'
import * as path from 'node:path'

// Ensures production renderer & main outputs contain zero sourcemap/debug leaks (lesson learned from OMS 2.1.3 benchmark)
const dirs = ['dist-renderer', 'dist-electron']
for (const d of dirs) {
  if (!fs.existsSync(d)) {
    throw new Error(`Missing expected build directory: ${d}`)
  }
  const stack = [d]
  while (stack.length) {
    const cur = stack.pop()
    for (const entry of fs.readdirSync(cur, { withFileTypes: true })) {
      const full = path.join(cur, entry.name)
      if (entry.isDirectory()) stack.push(full)
      else if (entry.name.endsWith('.map')) {
        throw new Error(`Disallowed debug sourcemap found in release output: ${full}`)
      }
    }
  }
}
console.log('[verify-release-clean] Verified dist-renderer & dist-electron clean (0 .map/debug artifacts).')
