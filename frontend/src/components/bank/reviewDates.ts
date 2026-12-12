function dateValue(value: unknown) {
  const date = typeof value === 'string' ? value.slice(0, 10) : ''
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date) || !Number.isFinite(Date.parse(date))) return ''
  return new Date(date).toISOString().slice(0, 10) === date ? date : ''
}

export function reviewDates(fields: Record<string, unknown> = {}) {
  return {
    last: dateValue(fields.last_review || fields['上次复核']),
    next: dateValue(fields.next_review || fields['下次复核']),
  }
}
