import { tokenizeInline } from '@client/shared/ui/markdown/visibleMarkdownText';

function appendInline(element: HTMLElement, text: string) {
  for (const piece of tokenizeInline(text)) {
    if (piece.type === 'text') {
      element.append(piece.text);
      continue;
    }
    const tag = piece.type === 'bold' ? 'strong' : piece.type === 'italic' ? 'em' : 'code';
    const span = document.createElement(tag);
    span.textContent = piece.text;
    element.append(span);
  }
}

/** Build the editor view without changing the generated source or interpreting raw HTML. */
export function canvasTextHtml(text: string, generated: boolean) {
  const root = document.createElement('div');
  let list: HTMLOListElement | HTMLUListElement | undefined;
  let codeBlock: { marker: string; lines: string[] } | undefined;
  let firstHeadingLevel: number | undefined;
  const appendCodeBlock = (lines: string[]) => {
    const pre = document.createElement('pre');
    const code = document.createElement('code');
    code.textContent = lines.join('\n');
    pre.append(code);
    root.append(pre);
  };

  for (const line of text.split(/\r\n?|\n/)) {
    const fence = generated ? /^[ \t]*(`{3,}|~{3,})(.*)$/.exec(line) : null;
    if (codeBlock) {
      if (fence && fence[1].startsWith(codeBlock.marker) && !fence[2].trim()) {
        appendCodeBlock(codeBlock.lines);
        codeBlock = undefined;
      } else {
        codeBlock.lines.push(line);
      }
      continue;
    }
    if (fence) {
      codeBlock = { marker: fence[1], lines: [] };
      list = undefined;
      continue;
    }

    const item = generated ? /^[ \t]*(?:([-+*•])|(\d+)[.)])[ \t]+(.+)$/.exec(line) : null;
    if (item) {
      const tag = item[2] ? 'ol' : 'ul';
      if (!list || list.localName !== tag) {
        list = document.createElement(tag);
        if (list instanceof HTMLOListElement && Number(item[2]) !== 1) list.start = Number(item[2]);
        root.append(list);
      }
      const li = document.createElement('li');
      appendInline(li, item[3]);
      list.append(li);
      continue;
    }
    list = undefined;
    if (generated && !line.trim()) continue;

    if (generated && /^[ \t]*(?:-{3,}|\*{3,}|_{3,})[ \t]*$/.test(line)) {
      root.append(document.createElement('hr'));
      continue;
    }
    const heading = generated ? /^[ \t]*(#{1,6})[ \t]+(.+?)\s*$/.exec(line) : null;
    const sectionLabel = generated && /^【[^【】\r\n]{1,50}】$/.test(line.trim()) && !/结束】$/.test(line.trim());
    const quote = generated ? /^>[ \t]+(.*)$/.exec(line) : null;
    let tag = quote ? 'blockquote' : 'p';
    if (heading) {
      firstHeadingLevel ??= heading[1].length;
      tag = heading[1].length > firstHeadingLevel ? 'h3' : 'h2';
    } else if (sectionLabel) {
      tag = 'h2';
    }
    const block = document.createElement(tag);
    if (generated) appendInline(block, heading?.[2] ?? quote?.[1] ?? line);
    else block.textContent = line;
    if (!line) block.append(document.createElement('br'));
    root.append(block);
  }
  if (codeBlock) appendCodeBlock(codeBlock.lines);
  return root.innerHTML;
}
