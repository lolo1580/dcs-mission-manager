<script>
  import { toasts, dismissToast, pauseToast, resumeToast, runToastAction } from '../toast.js';

  const COLORS = {
    success: 'var(--green)',
    error: 'var(--red)',
    info: 'var(--blue)',
  };
</script>

<div class="toasts" aria-live="polite" aria-atomic="false">
  {#each $toasts as toast (toast.id)}
    <div
      class="toast"
      style="--toast-color:{COLORS[toast.tone] ?? COLORS.info}"
      role="status"
      on:mouseenter={() => pauseToast(toast.id)}
      on:mouseleave={() => resumeToast(toast.id)}
      on:focusin={() => pauseToast(toast.id)}
      on:focusout={() => resumeToast(toast.id)}
    >
      <button class="message" on:click={() => dismissToast(toast.id)}>{toast.message}</button>
      {#if toast.actionLabel}
        <button class="action" on:click={() => runToastAction(toast.id)}>{toast.actionLabel}</button>
      {/if}
    </div>
  {/each}
</div>

<style>
  .toasts {
    position: fixed;
    right: 1rem;
    bottom: 1rem;
    z-index: 60;
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
    max-width: min(420px, calc(100vw - 2rem));
    pointer-events: none;
  }

  .toast {
    pointer-events: auto;
    display: flex;
    align-items: center;
    gap: 0.35rem;
    padding-right: 0.4rem;
    color: var(--text);
    background: var(--panel-2);
    border: 1px solid var(--border-strong);
    border-left: 3px solid var(--toast-color);
    border-radius: var(--radius);
    box-shadow: var(--shadow);
    font-size: 0.8rem;
  }

  .message {
    flex: 1;
    padding: 0.55rem 0.75rem;
    color: inherit;
    text-align: left;
    background: none;
    border: 0;
    font-size: inherit;
    cursor: pointer;
  }

  .action {
    flex: none;
    padding: 0.28rem 0.55rem;
    color: var(--blue);
    background: color-mix(in srgb, var(--blue) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--blue) 45%, transparent);
    border-radius: var(--radius-sm);
    font-size: 0.74rem;
    font-weight: 600;
    cursor: pointer;
  }

  .action:hover {
    color: var(--text);
    background: color-mix(in srgb, var(--blue) 22%, transparent);
  }
</style>
