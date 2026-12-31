<script setup lang="ts">
/**
 * AddMCPServerModal — the "Add your own" MCP entry points of the
 * "Add capability" surface (install-framework-01DOGF0B WP04).
 *
 * Tabs:
 *   - Paste config: translate Claude Desktop / Cursor mcpServers JSON.
 *   - Custom recipe: form-based recipe author for stdio/http/sse.
 *
 * The Registry tab (RegistryTab.vue) is retired: browsing and installing
 * catalog recipes happens in the surface's one list (CapabilitySurface.vue),
 * so there is exactly one browse-and-install path for MCP recipes.
 *
 * The modal uses the same no-radix-vue, fixed-overlay shape as
 * RecipeKeyPromptModal.vue (the existing modal primitive in this project).
 */
import { ref } from 'vue';
import PasteConfigTab from './PasteConfigTab.vue';
import CustomRecipeTab from './CustomRecipeTab.vue';
import type { Recipe } from '@/lib/types';

type TabId = 'paste' | 'custom';

const props = withDefaults(
  defineProps<{
    open: boolean;
    /** When provided, pre-fills the Custom tab for edit mode. */
    editRecipe?: Recipe | null;
    /** Existing recipe ids for the Custom tab shadow-warning check. */
    existingIds?: readonly string[];
    /** Which entry point opened the modal. Edit mode always lands on Custom. */
    initialTab?: TabId;
  }>(),
  {
    editRecipe: null,
    existingIds: () => [],
    initialTab: 'paste',
  },
);

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'installed'): void;
}>();

const activeTab = ref<TabId>(props.editRecipe ? 'custom' : props.initialTab);

const tabs: { id: TabId; label: string }[] = [
  { id: 'paste', label: 'Paste config' },
  { id: 'custom', label: 'Custom recipe' },
];

function close() {
  emit('close');
}

function onInstalled() {
  emit('installed');
  emit('close');
}

function onImported() {
  emit('installed');
  emit('close');
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault();
    close();
  }
}
</script>

<template>
  <div
    v-if="open"
    class="fixed inset-0 z-50 flex items-center justify-center"
    role="dialog"
    aria-modal="true"
    aria-label="Add MCP Server"
    data-testid="add-mcp-modal"
    @keydown="onKeydown"
  >
    <div class="absolute inset-0 bg-modal-overlay" @click="close" />
    <div
      class="relative z-10 w-[620px] max-w-[92vw] max-h-[85vh] overflow-hidden flex flex-col rounded-md border border-border-muted bg-surface-0 shadow-lg"
    >
      <!-- Header -->
      <header
        class="flex items-center justify-between border-b border-border-muted px-5 py-3"
      >
        <div>
          <div class="text-caption uppercase tracking-eyebrow text-ink-subtle">
            MCP Servers
          </div>
          <h2 class="mt-1 font-ui text-h3 font-semibold text-ink">
            Add MCP Server
          </h2>
        </div>
        <button
          type="button"
          class="text-caption text-ink-subtle hover:text-ink"
          data-testid="add-mcp-modal-close"
          @click="close"
        >
          Close
        </button>
      </header>

      <!-- Tab bar -->
      <nav
        class="flex gap-0 border-b border-border-muted bg-surface-1"
        role="tablist"
        data-testid="add-mcp-tabs"
      >
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :data-testid="`add-mcp-tab-${tab.id}`"
          :class="[
            'px-4 py-2.5 font-ui text-caption uppercase tracking-eyebrow border-b-2 -mb-px transition-colors',
            activeTab === tab.id
              ? 'border-accent text-accent-text'
              : 'border-transparent text-ink-subtle hover:text-ink',
          ]"
          @click="activeTab = tab.id"
        >
          {{ tab.label }}
        </button>
      </nav>

      <!-- Tab content -->
      <div class="flex-1 overflow-y-auto px-5 py-4">
        <PasteConfigTab
          v-if="activeTab === 'paste'"
          @imported="onImported"
        />
        <CustomRecipeTab
          v-else-if="activeTab === 'custom'"
          :initial-recipe="editRecipe"
          :existing-ids="existingIds"
          @saved="onInstalled"
          @cancel="close"
        />
      </div>
    </div>
  </div>
</template>
