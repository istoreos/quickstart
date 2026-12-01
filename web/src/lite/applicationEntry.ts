// Metadata is display data. Script entries and external URLs are never run.
export function applicationEntry(value: unknown): string | undefined {
  if (typeof value !== 'string' || value.length > 256 || !value.startsWith('/cgi-bin/luci/') ||
      !/^[a-zA-Z0-9/_.+-]+$/.test(value) || value.split('/').includes('..')) return undefined
  return value
}
