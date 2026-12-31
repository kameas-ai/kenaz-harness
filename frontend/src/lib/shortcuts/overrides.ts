/**
 * The user's shortcut rebinds (Settings.keyboardShortcuts), shared by
 * every handler that resolves a binding. Shell.vue loads them once at
 * boot and on save; handlers outside Shell (the chat view's chat-scope
 * shortcuts) read the same ref, so a rebind applies everywhere
 * (HARNESSUI-012).
 */
import { readonly, ref } from 'vue';

const overrides = ref<Record<string, string>>({});

export function setShortcutOverrides(next: Record<string, string>): void {
  overrides.value = { ...next };
}

export function useShortcutOverrides() {
  return readonly(overrides);
}
