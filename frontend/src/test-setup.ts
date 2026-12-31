// Vitest global setup. Anything common across the test suite goes here.

// ── happy-dom: spec-compliant Node.prototype.nodeName ────────────────────────
// Per WebIDL, `nodeName` is a single accessor on Node.prototype that returns
// the real name for every node type, and that is what browsers (WebKit, Blink,
// Gecko) and jsdom ship. happy-dom instead defines a base getter on
// Node.prototype that returns "" and overrides it on each subclass.
//
// DOMPurify >= 3.4.8 reads names through the getter captured from
// Node.prototype, so a clobbered `nodeName` own property cannot lie to it
// (GHSA-x4vx-rjvf-j5p4 hardening). Under happy-dom every element then looks
// nameless and sanitize() returns garbage, e.g. `<script>` survives. The
// product is unaffected because real webviews are spec-compliant. Verified:
// DOMPurify 3.4.17 under jsdom strips <script> and keeps allowlisted markup.
//
// This shim fixes only the base getter that the test DOM gets wrong. The
// real DOMPurify still runs, and the sanitize tests still exercise it.
// It must run before anything imports dompurify, because DOMPurify captures
// the getter when its factory runs at module load. Setup files run before
// test modules are imported. Remove it once happy-dom's base getter is
// spec-compliant: the probe below then skips the patch on its own.
{
  const nodeProto = window.Node.prototype;
  const baseGetter = Object.getOwnPropertyDescriptor(nodeProto, 'nodeName')?.get;
  if (baseGetter && baseGetter.call(document.createElement('p')) === '') {
    Object.defineProperty(nodeProto, 'nodeName', {
      configurable: true,
      enumerable: true,
      get(this: Node): string {
        // Defer to the most-derived own `nodeName` getter (happy-dom's
        // per-subclass implementation); this skips any instance-level
        // clobbering, matching browser semantics for the prototype getter.
        let proto = Object.getPrototypeOf(this) as object | null;
        while (proto && proto !== nodeProto) {
          const get = Object.getOwnPropertyDescriptor(proto, 'nodeName')?.get;
          if (get) return get.call(this) as string;
          proto = Object.getPrototypeOf(proto) as object | null;
        }
        return baseGetter.call(this) as string;
      },
    });
  }
}

// ── happy-dom: NodeIterator that survives removal of its reference node ──────
// Per DOM §6.1 (NodeIterator pre-removing steps), when the node an iterator
// last returned is removed, the iterator moves its reference so the next
// nextNode() continues with whatever now follows. Browsers and jsdom do this.
// happy-dom 20.x does not: after DOMPurify removes one disallowed node, the
// iterator stops, so every later sibling goes unsanitised under test —
// `<script>1</script><i onclick=x>z</i><script>2</script>` came back with the
// handler and the second script intact. That made sanitizer tests pass for
// the wrong reason (HARNESSUI-001). The product is unaffected; real webviews
// are spec-compliant.
//
// The shim replaces Document.prototype.createNodeIterator with a small
// tree-order iterator that remembers the node before its reference and
// resumes from there if the reference was detached. It must run before
// anything imports dompurify (DOMPurify captures the method at load). The
// probe skips the patch once happy-dom gets this right.
{
  const probeRoot = document.createElement('div');
  probeRoot.innerHTML = '<b></b><i></i>';
  const probe = document.createNodeIterator(probeRoot, 0x1);
  probe.nextNode(); // root
  const b = probe.nextNode();
  b?.parentNode?.removeChild(b);
  const afterRemoval = probe.nextNode();
  if (!afterRemoval || (afterRemoval as Element).tagName !== 'I') {
    const following = (node: Node, root: Node): Node | null => {
      if (node.firstChild) return node.firstChild;
      let cur: Node | null = node;
      while (cur && cur !== root) {
        if (cur.nextSibling) return cur.nextSibling;
        cur = cur.parentNode;
      }
      return null;
    };
    const preceding = (node: Node, root: Node): Node | null => {
      if (node === root) return null;
      let prev = node.previousSibling;
      if (!prev) return node.parentNode;
      while (prev.lastChild) prev = prev.lastChild;
      return prev;
    };
    const contains = (root: Node, node: Node): boolean => {
      for (let cur: Node | null = node; cur; cur = cur.parentNode) if (cur === root) return true;
      return false;
    };
    // Patch the prototype that actually owns the method (happy-dom's
    // documents do not inherit it from window.Document.prototype).
    let owner: object | null = Object.getPrototypeOf(document) as object;
    while (owner && !Object.prototype.hasOwnProperty.call(owner, 'createNodeIterator')) {
      owner = Object.getPrototypeOf(owner) as object | null;
    }
    Object.defineProperty(owner ?? window.Document.prototype, 'createNodeIterator', {
      configurable: true,
      writable: true,
      value(
        this: Document,
        root: Node,
        whatToShow = 0xffffffff,
        filter: NodeFilter | null = null,
      ): NodeIterator {
        let reference: Node | null = null;
        let anchor: Node | null = null; // node before `reference` when it was returned
        const accept = (n: Node): boolean => {
          if (!((whatToShow >>> 0) & (1 << (n.nodeType - 1)))) return false;
          if (!filter) return true;
          const fn = typeof filter === 'function' ? filter : filter.acceptNode.bind(filter);
          return fn(n) === 1;
        };
        const it = {
          root,
          whatToShow,
          filter,
          get referenceNode() {
            return reference ?? root;
          },
          pointerBeforeReferenceNode: reference === null,
          nextNode(): Node | null {
            let cand: Node | null;
            if (reference === null) cand = root;
            else if (contains(root, reference)) cand = following(reference, root);
            // Reference was removed: resume after the node that preceded it,
            // which yields whatever now occupies its old position.
            else if (anchor && contains(root, anchor)) cand = following(anchor, root);
            else cand = null;
            while (cand && !accept(cand)) cand = following(cand, root);
            if (cand) {
              anchor = preceding(cand, root);
              reference = cand;
            }
            return cand;
          },
          previousNode(): Node | null {
            throw new Error('test-setup NodeIterator shim: previousNode is not implemented');
          },
          detach() {},
        };
        return it as unknown as NodeIterator;
      },
    });
  }
}

// ── Wails bridge stub ────────────────────────────────────────────────────────
// useServedMode() detects served mode by checking for the absence of
// window.go.rpc.Bindings (the Wails-injected binding surface).  In tests the
// jsdom/happy-dom environment doesn't have Wails, so without this stub every
// test would see "served mode = true" and views would render the
// NotAvailableInServedMode panel instead of their real content.
//
// Inject a minimal stub so the detection returns false (desktop mode) in tests.
// Tests that specifically want to verify served-mode behaviour should mock
// useServedMode (via vi.mock) or use dispatchServedEvent directly.
(window as unknown as { go: unknown }).go = {
  rpc: { Bindings: Object.create(null) as object },
};

// ── axe-core / vitest-axe integration ────────────────────────────────────────
// Extend vitest `expect` with `toHaveNoViolations` so any test can assert:
//
//   const results = await axe(wrapper.element);
//   expect(results).toHaveNoViolations();
//
// The matcher is imported here so it is registered once, globally, before any
// test file runs. Tests import `axe` directly from 'vitest-axe'.
//
// Note: happy-dom does not implement CSS layout, so the `color-contrast` rule
// always reports false positives (computed contrast is 0/0). All a11y test
// files disable this rule explicitly with:
//   axe(el, { rules: { 'color-contrast': { enabled: false } } })
import { expect } from 'vitest';
import * as matchers from 'vitest-axe/matchers';
import { config } from '@vue/test-utils';
import { defineComponent, h } from 'vue';

expect.extend(matchers);

// ── Radix-Vue DialogPortal stub ──────────────────────────────────────────────
// The a11y-backlog-cleanup-01NDFSEX07 WP02 migration wrapped ArtifactPreview
// and the ProvidersView drawer in <DialogRoot><DialogPortal>. DialogPortal
// teleports content to document.body so wrapper.find() can't reach it from
// the test wrapper. Stub it as a transparent passthrough during tests —
// the production teleport behavior is preserved at build time.
const DialogPortalStub = defineComponent({
  name: 'DialogPortalStub',
  setup(_, { slots }) {
    return () => h('div', { 'data-testid': 'dialog-portal-stub' }, slots.default?.());
  },
});

config.global.stubs = {
  ...(config.global.stubs as Record<string, unknown> | undefined),
  DialogPortal: DialogPortalStub,
};
