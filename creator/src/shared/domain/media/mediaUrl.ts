/** Remove the query and fragment for suffix inspection, preserving relative and signed URLs at call sites. */
export function stripMediaUrlQueryAndFragment(url: string): string {
  return url.split(/[?#]/, 1)[0];
}

export function getMediaUrlExtension(url: string): string | undefined {
  return stripMediaUrlQueryAndFragment(url).match(/\.([a-z0-9]+)$/i)?.[1]?.toLowerCase();
}
