<script lang="ts">
import { iconGlyphs, type IconGlyph } from './iconGlyphs'
import { workspaceGlyphs } from './workspaceGlyphs'

// Resolve only authored data, once for the module. Unknown dynamic names use
// the app's original, offline TDesign sprite rather than an empty SVG.
const glyphs = new Map<string, IconGlyph>(Object.entries(iconGlyphs))
for (const [name, value] of Object.entries(workspaceGlyphs)) {
  if (glyphs.has(name)) continue
  const glyph = typeof value === 'string' ? glyphs.get(value) : value
  if (glyph) glyphs.set(name, glyph)
}
const sizes = new Map([['small', 't-size-s'], ['medium', 't-size-m'], ['large', 't-size-l']])
</script>

<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ name: string; size?: string | number; active?: boolean }>()
const glyph = computed(() => glyphs.get(props.name))
const sizeClass = computed(() => sizes.get(String(props.size)))
const fontSize = computed(() => {
  if (typeof props.size === 'number') return props.size + 'px'
  if (props.size && /^\d+(\.\d+)?$/.test(props.size)) return props.size + 'px'
  return sizeClass.value ? undefined : props.size
})
</script>

<template>
  <svg v-if="glyph" viewBox="0 0 24 24" width="1em" height="1em" fill="none"
    stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"
    class="t-icon kxz-icon" :class="['t-icon-' + name, sizeClass]" :style="{ fontSize }"
    :data-icon="name" :data-active="active || undefined" :data-motion="glyph.motion || 'draw'"
    focusable="false" aria-hidden="true">
    <path v-if="glyph.wash" class="kxz-icon__wash" :d="glyph.wash" fill="currentColor" stroke="none" />
    <path v-if="glyph.base" :d="glyph.base" />
    <path v-if="glyph.detail" class="kxz-icon__detail" :d="glyph.detail" pathLength="1" />
  </svg>
  <t-icon v-else :name="name" :size="fontSize || size?.toString()" aria-hidden="true" />
</template>

<style>
/* Scope to the icon itself, not to the owner of a slot or a teleported menu.
   Only the host owns focus, navigation, labels and the hit target. */
svg.kxz-icon { flex: none; fill: none; vertical-align: middle; }
.kxz-icon__wash { opacity: 0; }
.kxz-icon[data-active] .kxz-icon__wash { opacity: .11; }
.kxz-icon__detail { transform-origin: center; }

@media (prefers-reduced-motion: no-preference) {
  .kxz-icon__wash { transition: opacity var(--app-motion-instant) var(--app-ease-out); }
  .kxz-icon__detail {
    transition: transform var(--app-motion-fast) var(--app-ease-out),
                stroke-dashoffset var(--app-motion-fast) var(--app-ease-out);
  }
  .kxz-icon[data-motion="draw"] .kxz-icon__detail {
    stroke-dasharray: 1 1;
    stroke-dashoffset: var(--kxz-rest, 0);
  }
  .kxz-icon[data-motion="rise"]  { --kxz-gesture: translateY(-1.25px); }
  .kxz-icon[data-motion="fall"]  { --kxz-gesture: translateY(1.25px); }
  .kxz-icon[data-motion="left"]  { --kxz-gesture: translateX(-1.25px); }
  .kxz-icon[data-motion="right"] { --kxz-gesture: translateX(1.25px); }
  .kxz-icon[data-motion="turn"]  { --kxz-gesture: rotate(15deg); }
  .kxz-icon[data-motion="open"] .kxz-icon__detail {
    transform-box: fill-box;
    transform-origin: center bottom;
    transform: scaleY(var(--kxz-open, 1));
  }

  .kxz-icon[data-motion="extend"] .kxz-icon__detail {
    transform: scale(var(--kxz-extend, 1));
  }

  /* Do not shorten the tick on static badges, or animate unrelated controls
     in a clickable table row. Only direct icons and known icon slots opt in. */
  :where(button, a, [role="button"], [role="menuitem"], [role="tab"], [data-kxz-action]):not(:disabled, [aria-disabled="true"], .t-is-disabled) > .kxz-icon:not([data-icon="loading"]),
  .t-dropdown__item:not(.t-dropdown__item--disabled) .t-dropdown__item-icon {
    --kxz-rest: .22;
    --kxz-open: .84;
    --kxz-extend: .88;
  }
  :where(button, a, [role="button"], [role="menuitem"], [role="tab"], [data-kxz-action]):not(:disabled, [aria-disabled="true"], .t-is-disabled):is(:hover, :focus-visible, :active, [aria-current="page"], [aria-pressed="true"], [aria-selected="true"]) > .kxz-icon:not([data-icon="loading"]) .kxz-icon__detail,
  button:enabled:is(:hover, :focus-visible, :active) > :is(.bell__icon, .t-button__icon) .kxz-icon__detail,
  .t-dropdown__item:not(.t-dropdown__item--disabled):is(:hover, :focus-visible) .t-dropdown__item-icon .kxz-icon__detail,
  .kxz-icon[data-active][data-icon] .kxz-icon__detail {
    stroke-dashoffset: 0;
    transform: var(--kxz-gesture, none);
  }
}

/* Loading already spins on the root via .t-icon-loading or its host style.
   Do not layer another rotation or let page-specific spinners override reduce. */
@media (prefers-reduced-motion: reduce) {
  svg.t-icon-loading, .t-loading svg.t-loading__gradient,
  svg.kxz-icon.t-icon[data-icon], .kxz-icon .kxz-icon__detail {
    animation: none;
    transition: none;
  }
}
</style>
