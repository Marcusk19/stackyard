import type { Service } from './api.ts'

export const outdated = (services: Service[]) => services.some(s => s.update?.state === 'available')

/** When the oldest answer came in, and which services could not be checked and why. */
export function checks(services: Service[]): { since: string; failed: string[] } {
  const since: string[] = []
  const why = new Map<string, string[]>()
  for (const { name, update } of services) {
    if (update?.state === 'unknown') why.set(update.reason!, [...why.get(update.reason!) ?? [], name])
    else if (update?.checked) since.push(update.checked)
  }
  return {
    since: since.sort((a, b) => Date.parse(a) - Date.parse(b))[0] ?? '',
    failed: [...why].map(([reason, names]) => `Could not check ${names.join(', ')} for a newer image: ${reason}.`),
  }
}
