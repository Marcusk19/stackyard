/** Sizes the way container tools print them: 1 kB is 1000 bytes, three digits. */
export function formatSize(bytes: number): string {
  const units = ['B', 'kB', 'MB', 'GB', 'TB', 'PB']
  let n = bytes
  let u = 0
  while (Number(n.toPrecision(3)) >= 1000 && u < units.length - 1) { n /= 1000; u++ }
  return `${Number(n.toPrecision(3))} ${units[u]}`
}

export const count = (n: number, thing: string) => `${n} ${thing}${n === 1 ? '' : 's'}`

/** Reproducible builds set the date to 1970 or 1980, which says nothing. */
export const hasDate = (iso: string | null): iso is string => !!iso && Date.parse(iso) > Date.UTC(1981, 0)
