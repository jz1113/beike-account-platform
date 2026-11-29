export function coverBatchFileName(title: string, suffix = '') {
  // eslint-disable-next-line no-control-regex -- ZIP entry names must exclude ASCII control characters.
  const stem = title.replace(/[\\/:*?"<>|\x00-\x1f]/g, '_').replace(/[. ]+$/, '') || '封面';
  const encoder = new TextEncoder();
  const limit = 255 - encoder.encode(suffix + '.png').length;
  let size = 0;
  let name = '';
  for (const character of stem) {
    size += encoder.encode(character).length;
    if (size > limit) break;
    name += character;
  }
  return (name.replace(/[. ]+$/, '') || '封面') + suffix + '.png';
}
