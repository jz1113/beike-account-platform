import fs from 'fs'
import path from 'path'

const srcRoot = path.resolve('src')

function fixMultilineHandlers(content) {
  const re = /(@[\w.-]+=")\s*\n([\s\S]*?)\n(\s*)"/g
  return content.replace(re, (match, open, body, closeIndent) => {
    const indent = closeIndent + '  '
    const lines = body
      .split('\n')
      .map((line) => line.trim())
      .filter((line) => line.length > 0)
    const fixedLines = lines.map((line, idx) => {
      if (idx === lines.length - 1) return line
      if (/[;,{]$/.test(line)) return line
      return `${line};`
    })
    return `${open}\n${indent}${fixedLines.join(`\n${indent}`)}\n${closeIndent}"`
  })
}

function walk(dir) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      walk(full)
      continue
    }
    if (!entry.name.endsWith('.vue')) continue

    const original = fs.readFileSync(full, 'utf8')
    const fixed = fixMultilineHandlers(original)
    if (fixed !== original) {
      fs.writeFileSync(full, fixed)
      console.log(`fixed ${path.relative(process.cwd(), full)}`)
    }
  }
}

walk(srcRoot)
