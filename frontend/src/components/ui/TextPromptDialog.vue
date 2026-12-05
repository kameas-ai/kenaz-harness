<script setup lang="ts">
/**
 * TextPromptDialog — an in-app replacement for window.prompt
 * (HARNESSUI-010).
 *
 * window.prompt is not a dependable control here: a WebView without a UI
 * delegate returns null without showing anything, and it cannot be
 * styled, labelled or tested like the rest of the app. This asks for one
 * line of text inside BaseDialog (focus trap, Escape to cancel).
 */
import { nextTick, ref, watch } from 'vue';
import BaseDialog from '@/components/ui/BaseDialog.vue';
import Button from '@/components/ui/Button.vue';

const props = withDefaults(
  defineProps<{
    open: boolean;
    title: string;
    label: string;
    initialValue?: string;
    confirmLabel?: string;
  }>(),
  { initialValue: '', confirmLabel: 'Save' },
);

const emit = defineEmits<{
  (e: 'confirm', value: string): void;
  (e: 'cancel'): void;
}>();

const value = ref(props.initialValue);
const inputEl = ref<HTMLInputElement | null>(null);

watch(
  () => props.open,
  async (isOpen) => {
    if (!isOpen) return;
    value.value = props.initialValue;
    await nextTick();
    inputEl.value?.focus();
    inputEl.value?.select();
  },
  { immediate: true },
);

function submit() {
  emit('confirm', value.value);
}
</script>

<template>
  <BaseDialog
    :open="open"
    :title="title"
    :close-on-overlay-click="true"
    panel-class="w-full max-w-sm rounded-md border border-border-muted bg-surface-1 p-5 shadow-xl"
    @close="emit('cancel')"
  >
    <form data-testid="text-prompt-dialog" @submit.prevent="submit">
      <h2 class="font-ui text-h3 font-semibold text-ink">{{ title }}</h2>
      <label class="mt-3 flex flex-col gap-1 font-ui text-sm text-ink-muted">
        {{ label }}
        <input
          ref="inputEl"
          v-model="value"
          type="text"
          class="rounded-sm border border-border-muted bg-surface-2 px-2 py-1.5 font-ui text-sm text-ink"
          data-testid="text-prompt-input"
        />
      </label>
      <div class="mt-5 flex justify-end gap-2">
        <Button variant="ghost" type="button" data-testid="text-prompt-cancel" @click="emit('cancel')">
          Cancel
        </Button>
        <Button variant="accent" type="submit" data-testid="text-prompt-confirm">
          {{ confirmLabel }}
        </Button>
      </div>
    </form>
  </BaseDialog>
</template>
