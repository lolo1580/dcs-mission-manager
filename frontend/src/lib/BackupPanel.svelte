<script>
  /**
   * Player-profile backup: archive the parts of DCS's Saved Games folder that are
   * painful to lose (logbook, bindings, options…), list what has been saved, and
   * restore an archive back. Categories are selectable; restore can be dry-run so
   * the user sees what it would touch before committing.
   */
  import { onMount } from 'svelte';
  import { t } from './i18n.js';
  import Modal from './ui/Modal.svelte';

  let categories = [];
  let selected = new Set();
  let backups = [];
  let generalBackups = [];
  let mappings = null;
  let mappingArchives = [];
  let mappingSelected = new Set();
  let directory = '';
  let savedGames = '';
  let loading = true;
  let busy = false;
  let mappingBusy = false;
  let error = '';
  let notice = '';

  let autoSettings = {
    auto: false,
    interval: 'daily',
    hour: 3,
    retention: 5,
    categories: [],
    mappings: false,
    lastRun: 0,
    lastResult: '',
  };
  let autoNextRun = 0;
  let autoBusy = false;

  let mappingRestore = null;
  let mappingRestoreAircraft = new Set();
  let mappingRestoreResult = null;
  let restoreBusy = false;

  $: restoreAircraftNames = mappingRestore
    ? mappingRestore.aircraft?.length
      ? mappingRestore.aircraft
      : (mappings?.aircraft ?? []).map((a) => a.name)
    : [];

  const HOURS = [...Array(24).keys()];
  const RETENTIONS = [1, 3, 5, 10, 20, 50];

  async function getJSON(url) {
    const r = await fetch(url, { cache: 'no-store' });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || url + ' -> ' + r.status);
    return r.json();
  }

  async function postJSON(url, body) {
    const r = await fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || url + ' -> ' + r.status);
    return r.json();
  }

  async function reload() {
    loading = true;
    error = '';
    try {
      const [cfg, list, mappingData, settingsData] = await Promise.all([
        getJSON('/api/backup/categories'),
        getJSON('/api/backup'),
        getJSON('/api/backup/mappings'),
        getJSON('/api/backup/settings'),
      ]);
      categories = cfg.categories ?? [];
      directory = cfg.directory ?? '';
      savedGames = cfg.savedGames ?? '';
      autoSettings = { ...autoSettings, ...(settingsData.settings ?? {}) };
      autoNextRun = settingsData.nextRun ?? 0;
      if (selected.size === 0) selected = new Set(cfg.default ?? []);
      backups = list.backups ?? [];
      generalBackups = backups.filter(
        (a) => !(a.categories?.length === 1 && a.categories[0] === 'input')
      );
      mappings = mappingData.mappings ?? null;
      mappingArchives = mappingData.archives ?? [];
      const names = (mappings?.aircraft ?? []).map((a) => a.name);
      if (mappingSelected.size === 0) {
        mappingSelected = new Set(names);
      } else {
        const kept = new Set([...mappingSelected].filter((name) => names.includes(name)));
        mappingSelected = kept.size === 0 ? new Set(names) : kept;
      }
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      loading = false;
    }
  }

  function toggle(id) {
    const next = new Set(selected);
    next.has(id) ? next.delete(id) : next.add(id);
    selected = next;
  }

  function toggleAutoCategory(id) {
    const next = new Set(autoSettings.categories ?? []);
    next.has(id) ? next.delete(id) : next.add(id);
    autoSettings = { ...autoSettings, categories: [...next] };
  }

  async function saveAuto() {
    autoBusy = true;
    error = '';
    notice = '';
    try {
      const r = await fetch('/api/backup/settings', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          ...autoSettings,
          hour: Number(autoSettings.hour),
          retention: Number(autoSettings.retention),
        }),
      });
      if (!r.ok) {
        const body = await r.json().catch(() => ({}));
        throw new Error(body.error || `HTTP ${r.status}`);
      }
      const body = await r.json();
      autoSettings = body.settings;
      autoNextRun = body.nextRun ?? 0;
      notice = $t('backup.auto.saved');
    } catch (e) {
      error = $t('backup.auto.error', { detail: String(e.message ?? e) });
    } finally {
      autoBusy = false;
    }
  }

  function openMappingRestore(archive) {
    mappingRestore = archive;
    const available = archive.aircraft?.length
      ? archive.aircraft
      : (mappings?.aircraft ?? []).map((a) => a.name);
    mappingRestoreAircraft = new Set(available);
    mappingRestoreResult = null;
  }

  function closeMappingRestore() {
    if (restoreBusy) return;
    mappingRestore = null;
    mappingRestoreAircraft = new Set();
    mappingRestoreResult = null;
  }

  function toggleRestoreAircraft(name) {
    const next = new Set(mappingRestoreAircraft);
    next.has(name) ? next.delete(name) : next.add(name);
    mappingRestoreAircraft = next;
    mappingRestoreResult = null;
  }

  async function restoreMappingSelection(dryRun) {
    if (!mappingRestore) return;
    const available = mappingRestore.aircraft?.length
      ? mappingRestore.aircraft
      : (mappings?.aircraft ?? []).map((a) => a.name);
    const chosen = available.filter((name) => mappingRestoreAircraft.has(name));
    if (chosen.length === 0) {
      error = $t('backup.mappings.selectOne');
      return;
    }
    restoreBusy = true;
    error = '';
    notice = '';
    try {
      // Selecting every current aircraft means a full restore, which keeps the
      // archive's root files (disabled.lua) consistent.
      const aircraft = chosen.length === available.length ? [] : chosen;
      const res = await postJSON('/api/backup/mappings/restore', {
        name: mappingRestore.name,
        dryRun,
        aircraft,
      });
      mappingRestoreResult = res.result;
      if (!dryRun) {
        notice = $t('backup.mappings.restored', {
          files: res.result.files,
          name: mappingRestore.name,
        });
        await reload();
        // closeMappingRestore refuses to run while a restore is marked busy.
        restoreBusy = false;
        closeMappingRestore();
      }
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      restoreBusy = false;
    }
  }

  async function createBackup() {
    busy = true;
    error = '';
    notice = '';
    try {
      const res = await postJSON('/api/backup', { categories: [...selected] });
      notice = `Saved ${res.backup.entries} file(s) to ${res.backup.name}`;
      await reload();
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      busy = false;
    }
  }

  function toggleMapping(name) {
    const next = new Set(mappingSelected);
    next.has(name) ? next.delete(name) : next.add(name);
    mappingSelected = next;
  }

  function selectAllMappings() {
    mappingSelected = new Set((mappings?.aircraft ?? []).map((a) => a.name));
  }

  function clearMappings() {
    mappingSelected = new Set();
  }

  async function createMappings() {
    const names = (mappings?.aircraft ?? []).map((a) => a.name);
    const chosen = names.filter((name) => mappingSelected.has(name));
    if (chosen.length === 0) {
      error = $t('backup.mappings.selectOne');
      return;
    }
    // Selecting every aircraft means a full mapping backup, including root
    // files such as disabled.lua.
    const aircraft = chosen.length === names.length ? [] : chosen;
    mappingBusy = true;
    error = '';
    notice = '';
    try {
      const res = await postJSON('/api/backup/mappings', { aircraft });
      notice = $t('backup.mappings.saved', {
        count: chosen.length,
        name: res.backup.name,
      });
      await reload();
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      mappingBusy = false;
    }
  }

  async function restoreMappings(a, dryRun, aircraft = []) {
    mappingBusy = true;
    error = '';
    notice = '';
    try {
      const res = await postJSON('/api/backup/mappings/restore', { name: a.name, dryRun, aircraft });
      const r = res.result;
      notice = $t(dryRun ? 'backup.mappings.dryRun' : 'backup.mappings.restored', {
        files: r.files,
        name: a.name,
      });
      if (!dryRun) await reload();
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      mappingBusy = false;
    }
  }


  async function restore(a, dryRun) {
    busy = true;
    error = '';
    notice = '';
    try {
      const res = await postJSON('/api/backup/restore', { name: a.name, dryRun });
      const r = res.result;
      notice = dryRun
        ? `Would restore ${r.files} file(s) from ${a.name}`
        : `Restored ${r.files} file(s) from ${a.name}${r.safetyBackup ? ' (safety copy kept)' : ''}`;
    } catch (e) {
      error = String(e.message ?? e);
    } finally {
      busy = false;
    }
  }

  function fmtDate(s) {
    return s ? new Date(s).toLocaleString() : '—';
  }

  function fmtSize(n) {
    if (!n) return '0 B';
    const u = ['B', 'KiB', 'MiB', 'GiB'];
    let i = 0;
    while (n >= 1024 && i < u.length - 1) {
      n /= 1024;
      i++;
    }
    return `${n.toFixed(i === 0 ? 0 : 1)} ${u[i]}`;
  }

  onMount(reload);
</script>

<section class="backup">
  <header>
    <h2>{$t('backup.title')}</h2>
    <button class="refresh" on:click={reload} disabled={busy || loading}>{$t('stats.refresh')}</button>
  </header>

  {#if error}<p class="error">{error}</p>{/if}
  {#if notice}<p class="notice">{notice}</p>{/if}

  {#if !savedGames && !loading}
    <p class="empty">{$t('backup.noSavedGames')}</p>
  {/if}

  <div class="block auto">
    <h3>{$t('backup.auto.title')}</h3>
    <p class="hint">{$t('backup.auto.hint')}</p>
    <label class="switch">
      <input type="checkbox" bind:checked={autoSettings.auto} />
      <span>{$t('backup.auto.enable')}</span>
    </label>
    <div class="auto-row">
      <label>
        <span>{$t('backup.auto.interval')}</span>
        <select bind:value={autoSettings.interval}>
          <option value="daily">{$t('backup.auto.daily')}</option>
          <option value="weekly">{$t('backup.auto.weekly')}</option>
        </select>
      </label>
      <label>
        <span>{$t('backup.auto.hour')}</span>
        <select bind:value={autoSettings.hour}>
          {#each HOURS as hour (hour)}
            <option value={hour}>{String(hour).padStart(2, '0')}:00</option>
          {/each}
        </select>
      </label>
      <label>
        <span>{$t('backup.auto.retention')}</span>
        <select bind:value={autoSettings.retention}>
          {#each RETENTIONS as count (count)}
            <option value={count}>{$t('backup.auto.retentionValue', { count })}</option>
          {/each}
        </select>
      </label>
    </div>
    <div class="cats">
      {#each categories as c (c.id)}
        <label class="cat" class:large={c.large}>
          <input type="checkbox" checked={autoSettings.categories?.includes(c.id)}
            on:change={() => toggleAutoCategory(c.id)} />
          <span class="label">{$t('backup.cat.' + c.id)}</span>
          {#if c.large}<span class="tag">{$t('backup.large')}</span>{/if}
        </label>
      {/each}
    </div>
    <label class="switch">
      <input type="checkbox" bind:checked={autoSettings.mappings} />
      <span>{$t('backup.auto.mappings')}</span>
    </label>
    <div class="auto-footer">
      <button class="primary" on:click={saveAuto} disabled={autoBusy}>
        {$t(autoBusy ? 'backup.auto.saving' : 'backup.auto.save')}
      </button>
      <span class="muted">
        {#if autoSettings.lastResult}
          {$t('backup.auto.last', { date: fmtDate(autoSettings.lastRun) })} · {autoSettings.lastResult}
        {:else}
          {$t('backup.auto.never')}
        {/if}
      </span>
      {#if autoSettings.auto && autoNextRun}
        <span class="muted">{$t('backup.auto.next', { date: fmtDate(autoNextRun) })}</span>
      {/if}
    </div>
  </div>

  <div class="block mappings">
    <h3>
      {$t('backup.mappings.title')}
      {#if mappings?.files}<span class="count">{mappings.files}</span>{/if}
    </h3>
    <p class="hint">{$t('backup.mappings.hint')}</p>
    {#if mappings?.files}
      <p class="mapping-summary">
        {$t('backup.mappings.summary', {
          aircraft: mappings.aircraft?.length ?? 0,
          files: mappings.files,
          size: fmtSize(mappings.bytes),
        })}
      </p>
      {#if mappings.aircraft?.length}
        <div class="mapping-tools">
          <button class="mini" type="button" on:click={selectAllMappings} disabled={mappingBusy}>{$t('backup.mappings.selectAll')}</button>
          <button class="mini" type="button" on:click={clearMappings} disabled={mappingBusy}>{$t('backup.mappings.selectNone')}</button>
          <span class="muted">
            {$t('backup.mappings.selectedCount', {
              selected: mappingSelected.size,
              total: mappings.aircraft.length,
            })}
          </span>
        </div>
        <div class="aircraft-list">
          {#each mappings.aircraft as aircraft (aircraft.name)}
            <label class="aircraft-chip" class:selected={mappingSelected.has(aircraft.name)}>
              <input
                type="checkbox"
                checked={mappingSelected.has(aircraft.name)}
                on:change={() => toggleMapping(aircraft.name)}
                disabled={mappingBusy}
              />
              <span>{aircraft.name}</span>
              <b>{aircraft.files}</b>
            </label>
          {/each}
        </div>
      {/if}
    {:else}
      <p class="empty">{$t('backup.mappings.noneFound')}</p>
    {/if}
    <button class="primary" on:click={createMappings} disabled={mappingBusy || !mappings?.files || mappingSelected.size === 0}>
      {$t(mappingBusy ? 'backup.mappings.saving' : 'backup.mappings.save')} ({mappingSelected.size})
    </button>

    {#if mappingArchives.length}
      <h4>{$t('backup.mappings.archives')}</h4>
      <table>
        <thead>
          <tr>
            <th>{$t('backup.col.name')}</th>
            <th>{$t('backup.col.date')}</th>
            <th>{$t('backup.col.size')}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each mappingArchives as a (a.name)}
            <tr>
              <td class="name" title={a.name}>
                {a.name}
                {#if a.tag === 'auto'}<span class="tag auto">{$t('backup.auto.badge')}</span>{/if}
                {#if a.aircraft?.length}<div class="archive-aircraft">{a.aircraft.join(', ')}</div>{/if}
              </td>
              <td class="num">{fmtDate(a.createdAt)}</td>
              <td class="num">{fmtSize(a.bytes)}</td>
              <td class="actions">
                <a class="link" href={'/api/backup/download/' + encodeURIComponent(a.name)} download>{$t('backup.download')}</a>
                <button on:click={() => restoreMappings(a, true)} disabled={mappingBusy}>{$t('backup.dryRun')}</button>
                <button class="danger" on:click={() => openMappingRestore(a)} disabled={mappingBusy}>{$t('backup.restore')}</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>

  <div class="block">
    <h3>{$t('backup.create')}</h3>
    <p class="hint">{$t('backup.hint')}</p>
    <div class="cats">
      {#each categories as c (c.id)}
        <label class="cat" class:large={c.large}>
          <input type="checkbox" checked={selected.has(c.id)} on:change={() => toggle(c.id)} />
          <span class="label">{$t('backup.cat.' + c.id)}</span>
          {#if c.large}<span class="tag">{$t('backup.large')}</span>{/if}
        </label>
      {/each}
    </div>
    <button class="primary" on:click={createBackup} disabled={busy || selected.size === 0}>
      {$t('backup.run')}
    </button>
  </div>

  <div class="block">
    <h3>{$t('backup.archives')} {#if generalBackups.length}<span class="count">{generalBackups.length}</span>{/if}</h3>
    {#if loading}
      <p class="empty">{$t('debriefs.loading')}</p>
    {:else if generalBackups.length === 0}
      <p class="empty">{$t('backup.none')}</p>
    {:else}
      <table>
        <thead>
          <tr>
            <th>{$t('backup.col.name')}</th>
            <th>{$t('backup.col.date')}</th>
            <th>{$t('backup.col.size')}</th>
            <th>{$t('backup.col.categories')}</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {#each generalBackups as a (a.name)}
            <tr>
              <td class="name" title={a.name}>
                {a.name}
                {#if a.tag === 'auto'}<span class="tag auto">{$t('backup.auto.badge')}</span>{/if}
              </td>
              <td class="num">{fmtDate(a.createdAt)}</td>
              <td class="num">{fmtSize(a.bytes)}</td>
              <td class="cats-cell">
                {#each a.categories ?? [] as c (c)}<span class="tag">{c}</span>{/each}
              </td>
              <td class="actions">
                <a class="link" href={'/api/backup/download/' + encodeURIComponent(a.name)} download>{$t('backup.download')}</a>
                <button on:click={() => restore(a, true)} disabled={busy}>{$t('backup.dryRun')}</button>
                <button class="danger" on:click={() => restore(a, false)} disabled={busy}>{$t('backup.restore')}</button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
    {#if directory}<p class="hint">{$t('backup.dir')}: <code>{directory}</code></p>{/if}
  </div>
</section>

<Modal
  open={mappingRestore !== null}
  title={$t('backup.restoreAircraft.title', { name: mappingRestore?.name ?? '' })}
  subtitle={$t('backup.restoreAircraft.hint')}
  on:close={closeMappingRestore}
>
  {#if mappingRestore}
    {#if !mappingRestore.aircraft?.length}
      <p class="hint">{$t('backup.restoreAircraft.unknown')}</p>
    {/if}
    <div class="mapping-tools">
      <button class="mini" type="button" disabled={restoreBusy}
        on:click={() => { mappingRestoreAircraft = new Set(restoreAircraftNames); mappingRestoreResult = null; }}>
        {$t('backup.restoreAircraft.all')}
      </button>
      <button class="mini" type="button" disabled={restoreBusy}
        on:click={() => { mappingRestoreAircraft = new Set(); mappingRestoreResult = null; }}>
        {$t('backup.restoreAircraft.none')}
      </button>
      <span class="muted">
        {$t('backup.restoreAircraft.selected', { count: mappingRestoreAircraft.size })}
      </span>
    </div>
    <div class="aircraft-list">
      {#each restoreAircraftNames as name (name)}
        <label class="aircraft-chip" class:selected={mappingRestoreAircraft.has(name)}>
          <input type="checkbox" checked={mappingRestoreAircraft.has(name)}
            on:change={() => toggleRestoreAircraft(name)} disabled={restoreBusy} />
          <span>{name}</span>
        </label>
      {/each}
    </div>
    {#if mappingRestoreResult}
      <p class="notice">
        {$t('backup.restoreAircraft.result', { files: mappingRestoreResult.files })}
        {#if mappingRestoreResult.safetyBackup}· {$t('backup.restoreAircraft.safety')}{/if}
      </p>
    {/if}
  {/if}

  <div slot="footer" class="modal-actions">
    <span class="spacer"></span>
    <button class="btn" on:click={closeMappingRestore} disabled={restoreBusy}>{$t('checklist.cancel')}</button>
    <button class="btn" on:click={() => restoreMappingSelection(true)} disabled={restoreBusy}>
      {$t('backup.restoreAircraft.dryRun')}
    </button>
    <button class="btn primary" on:click={() => restoreMappingSelection(false)} disabled={restoreBusy || mappingRestoreAircraft.size === 0}>
      {$t('backup.restoreAircraft.restore')}
    </button>
  </div>
</Modal>

<style>
  .backup {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    padding: 0.9rem 1rem;
    overflow-y: auto;
  }

  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.6rem;
    margin-bottom: 0.7rem;
  }

  h2 {
    margin: 0;
    font-size: 0.8rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--muted);
  }

  h3 {
    margin: 0 0 0.4rem;
    font-size: 0.82rem;
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
  }

  .refresh {
    padding: 0.28rem 0.6rem;
    font-size: 0.76rem;
    color: var(--muted);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    cursor: pointer;
  }

  .refresh:hover:not(:disabled) {
    color: var(--text);
    border-color: var(--blue);
  }

  .block {
    margin-bottom: 1.1rem;
    padding-bottom: 1rem;
    border-bottom: 1px solid var(--border);
  }

  .hint {
    margin: 0.2rem 0 0.6rem;
    color: var(--muted);
    font-size: 0.76rem;
  }

  .mapping-summary {
    margin: 0.1rem 0 0.45rem;
    color: var(--text);
    font-size: 0.78rem;
  }

  .aircraft-list {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-bottom: 0.6rem;
  }

  .mapping-tools {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.4rem;
  }

  .mini {
    padding: 0.18rem 0.45rem;
    color: var(--muted);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 0.7rem;
    cursor: pointer;
  }

  .mini:hover:not(:disabled) {
    color: var(--text);
    border-color: var(--blue);
  }

  .aircraft-chip {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.25rem 0.5rem;
    font-size: 0.76rem;
    color: var(--muted);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 8px;
    cursor: pointer;
  }

  .aircraft-chip.selected {
    color: var(--text);
    border-color: color-mix(in srgb, var(--blue) 45%, var(--border));
    background: var(--blue-soft);
  }

  .aircraft-chip input {
    accent-color: var(--blue);
  }

  .aircraft-chip b {
    color: var(--faint);
    font-size: 0.68rem;
    font-variant-numeric: tabular-nums;
  }

  .archive-aircraft {
    max-width: 220px;
    margin-top: 0.1rem;
    color: var(--faint);
    font-size: 0.66rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mappings h4 {
    margin: 0.8rem 0 0.35rem;
    font-size: 0.76rem;
    color: var(--muted);
    font-weight: 600;
  }

  .count {
    color: var(--muted);
    font-weight: 400;
  }

  .cats {
    display: flex;
    flex-wrap: wrap;
    gap: 0.4rem;
    margin-bottom: 0.7rem;
  }

  .cat {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.3rem 0.6rem;
    font-size: 0.78rem;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 8px;
    cursor: pointer;
  }

  .cat input {
    accent-color: var(--blue);
  }

  .cat .tag {
    color: var(--muted);
    font-size: 0.66rem;
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0 0.35rem;
  }

  .primary {
    padding: 0.4rem 0.9rem;
    font-size: 0.8rem;
    color: var(--text);
    background: color-mix(in srgb, var(--blue) 30%, var(--bg));
    border: 1px solid var(--blue);
    border-radius: 7px;
    cursor: pointer;
  }

  .primary:disabled {
    opacity: 0.5;
    cursor: default;
  }

  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.78rem;
  }

  th {
    text-align: left;
    font-weight: 500;
    color: var(--muted);
    padding: 0.3rem 0.4rem;
    border-bottom: 1px solid var(--border);
    font-size: 0.7rem;
  }

  td {
    padding: 0.32rem 0.4rem;
    border-top: 1px solid var(--border);
    vertical-align: middle;
  }

  td.num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }

  .name {
    max-width: 220px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .cats-cell .tag {
    display: inline-block;
    margin: 0 0.2rem 0.15rem 0;
    padding: 0.02rem 0.35rem;
    font-size: 0.66rem;
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 999px;
  }

  .actions {
    text-align: right;
    white-space: nowrap;
  }

  .actions button,
  .actions .link {
    margin-left: 0.3rem;
    padding: 0.2rem 0.5rem;
    font-size: 0.74rem;
    color: var(--muted);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    cursor: pointer;
    text-decoration: none;
  }

  .actions button:hover,
  .actions .link:hover {
    color: var(--text);
    border-color: var(--blue);
  }

  .actions .danger:hover {
    color: #ff8a8a;
    border-color: #a5342f;
  }

  code {
    background: var(--bg);
    padding: 0.05rem 0.3rem;
    border-radius: 4px;
  }

  .empty {
    color: var(--muted);
    font-size: 0.8rem;
  }

  .error {
    color: #f0b429;
    font-size: 0.78rem;
  }

  .notice {
    color: var(--green);
    font-size: 0.78rem;
  }

  .switch {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0.35rem 0;
    font-size: 0.78rem;
    cursor: pointer;
  }

  .switch input {
    accent-color: var(--blue);
  }

  .auto-row {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin: 0.55rem 0 0.6rem;
  }

  .auto-row label {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    color: var(--muted);
    font-size: 0.76rem;
  }

  .auto-row select {
    padding: 0.26rem 0.4rem;
    color: var(--text);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 0.76rem;
  }

  .auto-footer {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.6rem;
    margin-top: 0.6rem;
  }

  .tag.auto {
    color: var(--blue);
    border-color: color-mix(in srgb, var(--blue) 45%, var(--border));
    background: color-mix(in srgb, var(--blue) 10%, transparent);
  }

  .muted {
    color: var(--muted);
    font-size: 0.74rem;
  }

  .modal-actions {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    width: 100%;
  }

  .modal-actions .spacer {
    flex: 1;
  }
</style>
