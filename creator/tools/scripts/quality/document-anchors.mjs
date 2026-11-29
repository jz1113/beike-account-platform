import fs from 'node:fs';

export function readDocumentAnchors(file) {
  if (!fs.statSync(file, { throwIfNoEntry: false })?.isFile()) return new Set();
  const markdown = fs.readFileSync(file, 'utf8');
  const anchors = markdown.matchAll(/^ {0,3}<a\s+(?:id|name)=(["'])([^"']+)\1\s*>\s*<\/a>/gim);
  return new Set(Array.from(anchors, match => match[2]));
}
