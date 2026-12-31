<script setup lang="ts">
import { computed, ref, watch, nextTick, onBeforeUnmount } from 'vue';
import { useCommandPalette } from '@/lib/useCommandPalette';
import { useTheme } from '@/lib/useTheme';

/**
 * CommandPalette — Cmd/Ctrl+K modal palette (FR-010). Implements the
 * keyboard binding via useCommandPalette and renders a simple list +
 * filter. Radix-Vue's Dialog is the canonical primitive once the
 * shadcn-vue copy lands; this is the lightweight v1.0 surface.
 *
 * WP09 review fix: the theme toggle action is registered here (inside Vue
 * setup context) so it can call useTheme().cycle() which persists the choice
 * via client.settings.saveTheme. The previous approach directly manipulated
 * document.documentElement and dispatched a custom event that nothing listened
 * to, so the setting was not persisted.
 */
const palette = useCommandPalette();
const { cycle: cycleTheme } = useTheme();

// Register theme toggle — runs cycle() which persists via useTheme.set()
const unregisterThemeToggle = palette.register({
  id: 'palette.toggle-theme',
  label: 'Toggle theme',
  hint: 'Switch between dark and light mode',
  perform: () => {
    cycleTheme();
  },
});

onBeforeUnmount(() => {
  unregisterThemeToggle();
});
const filter = ref('');
const inputEl = ref<HTMLInputElement | null>(null);
const listEl = ref<HTMLElement | null>(null);
/** Index into `filtered` of the option the keyboard is on. */
const activeIndex = ref(0);
/** Where focus was before the palette opened; restored on close. */
let returnFocusEl: HTMLElement | null = null;

// `visible` is the capability/served-mode gate (see useCommandPalette.ts).
// Applied before the text filter so a gated-off destination can never be
// reached by typing its name.
const available = computed(() =>
  palette.actions.value.filter((a) => (a.visible ? a.visible() : true)),
);

const filtered = computed(() => {
  const q = filter.value.toLowerCase();
  if (!q) return available.value;
  return available.value.filter((a) => a.label.toLowerCase().includes(q));
});

const LISTBOX_ID = 'command-palette-listbox';
function optionId(id: string): string {
  return `command-palette-option-${id}`;
}
const activeDescendant = computed(() => {
  const a = filtered.value[activeIndex.value];
  return a ? optionId(a.id) : undefined;
});

watch(filtered, () => {
  activeIndex.value = 0;
});

watch(palette.isOpen, (open) => {
  if (open) {
    const active = document.activeElement;
    returnFocusEl = active instanceof HTMLElement && active !== document.body ? active : null;
    filter.value = '';
    activeIndex.value = 0;
    void nextTick(() => inputEl.value?.focus());
  } else {
    const el = returnFocusEl;
    returnFocusEl = null;
    if (el && el.isConnected) el.focus();
  }
});

function move(to: number) {
  const n = filtered.value.length;
  if (n === 0) return;
  activeIndex.value = ((to % n) + n) % n;
  void nextTick(() => {
    const id = activeDescendant.value;
    const el = id ? listEl.value?.querySelector<HTMLElement>(`#${CSS.escape(id)}`) : null;
    el?.scrollIntoView?.({ block: 'nearest' });
  });
}

/**
 * WAI-ARIA APG combobox keys (HARNESSUI-014): Down/Up move through the
 * options, Home/End jump, Enter runs the one the input points at. Tab
 * stays in the palette (it is modal and the input is its only focusable
 * element); Escape is handled by useCommandPalette.
 */
function onInputKeydown(e: KeyboardEvent) {
  switch (e.key) {
    case 'ArrowDown':
      e.preventDefault();
      move(activeIndex.value + 1);
      break;
    case 'ArrowUp':
      e.preventDefault();
      move(activeIndex.value - 1);
      break;
    case 'Home':
      if (filtered.value.length) {
        e.preventDefault();
        move(0);
      }
      break;
    case 'End':
      if (filtered.value.length) {
        e.preventDefault();
        move(filtered.value.length - 1);
      }
      break;
    case 'Enter': {
      const a = filtered.value[activeIndex.value];
      if (a) {
        e.preventDefault();
        void run(a.id);
      }
      break;
    }
    case 'Tab':
      e.preventDefault();
      break;
  }
}

async function run(id: string) {
  const a = available.value.find((x) => x.id === id);
  if (!a) return;
  await a.perform();
  palette.close();
}
</script>

<template>
  <div
    v-if="palette.isOpen.value"
    class="fixed inset-0 z-50 grid place-items-start pt-12"
    role="dialog"
    aria-modal="true"
    aria-label="Command palette"
    @click.self="palette.close()"
  >
    <div class="absolute inset-0 bg-modal-overlay" aria-hidden="true" @click="palette.close()"></div>
    <div
      class="relative w-[480px] max-w-[90vw] rounded-md border border-border-strong bg-surface-2 shadow-lg"
    >
      <div class="px-3 py-2 border-b border-border-muted">
        <input
          ref="inputEl"
          v-model="filter"
          type="text"
          role="combobox"
          aria-expanded="true"
          aria-autocomplete="list"
          :aria-controls="LISTBOX_ID"
          :aria-activedescendant="activeDescendant"
          class="w-full bg-transparent font-mono text-sm text-ink outline-none placeholder:text-ink-subtle"
          placeholder="Type a command…"
          aria-label="Filter commands"
          data-testid="command-palette-input"
          @keydown="onInputKeydown"
        />
      </div>
      <ul
        :id="LISTBOX_ID"
        ref="listEl"
        class="max-h-72 overflow-y-auto py-1"
        role="listbox"
        aria-label="Commands"
      >
        <li v-if="filtered.length === 0" class="px-3 py-2 text-sm text-ink-subtle" role="presentation">
          No matching commands
        </li>
        <li
          v-for="(a, i) in filtered"
          :id="optionId(a.id)"
          :key="a.id"
          class="px-3 py-2 cursor-pointer"
          :class="i === activeIndex ? 'bg-surface-3' : 'hover:bg-surface-3'"
          role="option"
          :aria-selected="i === activeIndex"
          :data-testid="`command-palette-option-${a.id}`"
          @mousemove="activeIndex = i"
          @click="run(a.id)"
        >
          <div class="font-ui text-sm text-ink">{{ a.label }}</div>
          <div v-if="a.hint" class="font-ui text-xs text-ink-subtle">
            {{ a.hint }}
          </div>
        </li>
      </ul>
    </div>
  </div>
</template>
