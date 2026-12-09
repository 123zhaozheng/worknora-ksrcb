/** Return the item to focus for a radio-menu navigation key. */
export function nextMenuItem(key: string, current: number, count: number): number | null {
  if (count < 1) return null
  if (key === 'Home') return 0
  if (key === 'End') return count - 1
  if (key !== 'ArrowDown' && key !== 'ArrowUp') return null
  if (current < 0 || current >= count) return key === 'ArrowDown' ? 0 : count - 1
  return (current + count + (key === 'ArrowDown' ? 1 : -1)) % count
}
