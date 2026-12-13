<script>
  /**
   * Settings: everything that configures the manager or the DCS side, gathered
   * behind one tab. Its inner sub-tabs are the modules installed on the DCS side,
   * the scripts and mods, backups and the debug log.
   */
  import LazyPanel from './LazyPanel.svelte';

  import { t } from './i18n.js';

  // "install" first: it is the place to check what is set up on the DCS side.
  let section = 'install';

  const SECTIONS = [
    { id: 'install', label: 'tab.install' },
    { id: 'modules', label: 'tab.modules' },
    { id: 'sync', label: 'sync.title' },
    { id: 'mcp', label: 'mcp.title' },
    { id: 'backup', label: 'backup.title' },
    { id: 'debug', label: 'debug.title' },
  ];
</script>

<section class="settings">
  <nav class="subtabs">
    {#each SECTIONS as s (s.id)}
      <button class:active={section === s.id} on:click={() => (section = s.id)}>{$t(s.label)}</button>
    {/each}
  </nav>

  <div class="body">
    {#if section === 'install'}
      <LazyPanel load={() => import('./InstallPanel.svelte')} />
    {:else if section === 'modules'}
      <LazyPanel load={() => import('./ModulesPanel.svelte')} />
    {:else if section === 'sync'}
      <LazyPanel load={() => import('./SyncPanel.svelte')} />
    {:else if section === 'mcp'}
      <LazyPanel load={() => import('./MCPPanel.svelte')} />
    {:else if section === 'backup'}
      <LazyPanel load={() => import('./BackupPanel.svelte')} />
    {:else if section === 'debug'}
      <LazyPanel load={() => import('./DebugPanel.svelte')} />
    {/if}
  </div>
</section>

<style>
  .settings {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
    min-height: 0;
  }

  .subtabs {
    display: flex;
    gap: 0.2rem;
    flex: none;
    padding: 0.4rem 0.9rem 0.5rem;
    background: var(--bg);
    border-bottom: 1px solid var(--border);
  }

  .subtabs button {
    padding: 0.28rem 0.7rem;
    font-size: 0.8rem;
    color: var(--muted);
    background: transparent;
    border: 1px solid transparent;
    border-radius: 6px;
    cursor: pointer;
  }

  .subtabs button:hover {
    color: var(--text);
    border-color: var(--border);
  }

  .subtabs button.active {
    color: var(--text);
    background: var(--panel);
    border-color: var(--border);
  }

  .body {
    flex: 1 1 auto;
    min-height: 0;
    min-width: 0;
  }
</style>
