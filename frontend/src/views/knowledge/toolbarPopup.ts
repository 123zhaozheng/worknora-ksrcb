// Both document and gallery filters can be taller than the space below their trigger.
export const toolbarPopupOptions = {
  modifiers: [{ name: 'preventOverflow', options: { padding: 12, altAxis: true, tether: false } }],
}
