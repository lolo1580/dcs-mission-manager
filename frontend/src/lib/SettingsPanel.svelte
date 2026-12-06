<script>
  /**
   * Settings: everything that configures the manager or the DCS side, gathered
   * behind one tab. Its inner sub-tabs are the modules installed on the DCS side,
   * the scripts and mods, backups and the debug log.
   */
  import ModulesPanel from './ModulesPanel.svelte';
  import InstallPanel from './InstallPanel.svelte';
  import BackupPanel from './BackupPanel.svelte';
  import DebugPanel from './DebugPanel.svelte';
  import SyncPanel from './SyncPanel.svelte';
  import SRSPanel from './SRSPanel.svelte';
  import MCPPanel from './MCPPanel.svelte';
  import { t } from './i18n.js';

  // "install" first: it is the place to check what is set up on the DCS side.
  let section = 'install';

  const SECTIONS = [
    { id: 'install', label: 'tab.install' },
    { id: 'modules', label: 'tab.modules' },
    { id: 'sync', label: 'sync.title' },
    { id: 'srs', label: 'srs.title' },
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
      <InstallPanel />
    {:else if section === 'modules'}
      <ModulesPanel />
    {:else if section === 'sync'}
      <SyncPanel />
    {:else if section === 'srs'}
      <SRSPanel />
    {:else if section === 'mcp'}
      <MCPPanel />
    {:else if section === 'backup'}
      <BackupPanel />
    {:else if section === 'debug'}
      <DebugPanel />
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
