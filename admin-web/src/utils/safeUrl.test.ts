import { describe, expect, it } from 'vitest';
import { toSafeHttpUrl } from './safeUrl';

describe('toSafeHttpUrl', () => {
  it('允许合法的 http 与 https 链接并保留路径、查询与锚点', () => {
    expect(toSafeHttpUrl('https://item.jd.com/100012345.html?ref=1#top')).toBe(
      'https://item.jd.com/100012345.html?ref=1#top',
    );
    expect(toSafeHttpUrl('  http://example.test/page  ')).toBe(
      'http://example.test/page',
    );
    expect(toSafeHttpUrl('HTTPS://EXAMPLE.TEST/path')).toBe(
      'https://example.test/path',
    );
  });

  it('拒绝 javascript / data / vbscript / file / ftp 等非 HTTP 协议', () => {
    expect(toSafeHttpUrl('javascript:alert(1)')).toBeNull();
    expect(toSafeHttpUrl('  JAVASCRIPT:alert(1)  ')).toBeNull();
    expect(toSafeHttpUrl('java\nscript:alert(1)')).toBeNull();
    expect(
      toSafeHttpUrl('data:text/html,<script>alert(1)</script>'),
    ).toBeNull();
    expect(toSafeHttpUrl('vbscript:msgbox(1)')).toBeNull();
    expect(toSafeHttpUrl('file:///etc/passwd')).toBeNull();
    expect(toSafeHttpUrl('ftp://example.test/file.zip')).toBeNull();
  });

  it('拒绝空值、相对路径、协议相对路径和畸形 URL', () => {
    expect(toSafeHttpUrl()).toBeNull();
    expect(toSafeHttpUrl(null)).toBeNull();
    expect(toSafeHttpUrl('')).toBeNull();
    expect(toSafeHttpUrl('   ')).toBeNull();
    expect(toSafeHttpUrl('/relative/path')).toBeNull();
    expect(toSafeHttpUrl('//evil.example.test/phish')).toBeNull();
    expect(toSafeHttpUrl('http:evil.example.test')).toBeNull();
    expect(toSafeHttpUrl('https://')).toBeNull();
    expect(toSafeHttpUrl('http-evil://example.test')).toBeNull();
  });
});
