<script>
  import { onMount } from 'svelte';
  import { t } from './i18n.js';

  let data = null;
  let form = { enabled: true, template: '', mooseLua: '' };
  let presetId = 'opencode';
  let loading = true;
  let saving = false;
  let saved = false;
  let copied = false;
  let error = '';

  async function getJSON(path, options) {
    const response = await fetch(path, {
      headers: { Accept: 'application/json', ...(options?.body ? { 'Content-Type': 'application/json' } : {}) },
      ...options,
    });
    const text = await response.text();
    let body = {};
    try {
      body = text ? JSON.parse(text) : {};
    } catch {
      body = { error: text };
    }
    if (!response.ok) throw new Error(body.error || `${response.status}`);
    return body;
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const body = await getJSON('/api/mcp/settings');
      data = body.settings ?? null;
      form = {
        enabled: data?.enabled ?? true,
        template: data?.template ?? data?.defaultTemplate ?? '',
        mooseLua: data?.mooseLua ?? '',
      };
      presetId = data?.templates?.find((item) => item.template === form.template)?.id || 'custom';
    } catch (err) {
      error = err.message;
    } finally {
      loading = false;
    }
  }

  async function save() {
    saving = true;
    saved = false;
    error = '';
    try {
      const body = await getJSON('/api/mcp/settings', {
        method: 'PUT',
        body: JSON.stringify({ enabled: !!form.enabled, template: form.template, mooseLua: form.mooseLua }),
      });
      data = body.settings ?? data;
      form = {
        enabled: data?.enabled ?? form.enabled,
        template: data?.template ?? form.template,
        mooseLua: data?.mooseLua ?? form.mooseLua,
      };
      presetId = data?.templates?.find((item) => item.template === form.template)?.id || 'custom';
      saved = true;
      setTimeout(() => (saved = false), 3000);
    } catch (err) {
      error = err.message;
    } finally {
      saving = false;
    }
  }

  function resetTemplate() {
    if (data?.defaultTemplate) {
      form.template = data.defaultTemplate;
      presetId = 'opencode';
    }
  }

  function applyPreset() {
    const preset = data?.templates?.find((item) => item.id === presetId);
    if (preset) form.template = preset.template;
  }

  function jsonEscape(value) {
    return JSON.stringify(value ?? '').slice(1, -1);
  }

  function render(template) {
    if (!data) return '';
    const url = data.url ?? '';
    return (template || data.defaultTemplate || '')
      .replaceAll('{{exe}}', 'dcsmanager')
      .replaceAll('{{command}}', 'dcsmanager')
      .replaceAll('{{url}}', jsonEscape(url))
      .replaceAll('{{endpoint}}', jsonEscape(`${url}/api/mcp`));
  }

  async function copyRendered() {
    try {
      await navigator.clipboard.writeText(render(form.template));
      copied = true;
      setTimeout(() => (copied = false), 2500);
    } catch (err) {
      error = err.message;
    }
  }

  onMount(load);
</script>

<section class="mcp">
  <header>
    <div>
      <h2>{$t('mcp.title')}</h2>
      <p class="muted">{$t('mcp.subtitle')}</p>
    </div>
    <button class="refresh" on:click={load} disabled={loading || saving}>{$t('mcp.refresh')}</button>
  </header>

  {#if error}<p class="error">{$t('mcp.error')} {error}</p>{/if}

  {#if loading && !data}
    <p class="muted">{$t('mcp.loading')}</p>
  {:else if data}
    <section class="card">
      <div class="status-row">
        <label class="toggle">
          <input type="checkbox" bind:checked={form.enabled} />
          <span>{$t('mcp.enabled')}</span>
        </label>
        <span class={`status ${data.enabled ? 'on' : 'off'}`}>
          {data.enabled ? $t('mcp.running') : $t('mcp.stopped')}
        </span>
      </div>
      <p class="hint">{$t('mcp.toggleHint')}</p>
      <p class="line"><span class="label">{$t('mcp.endpoint')}</span> <code>{data.endpoint}</code></p>
      <p class="line"><span class="label">{$t('mcp.command')}</span> <code>dcsmanager mcp</code></p>
      <p class="hint">{$t('mcp.commandHint')}</p>
      <label class="wide">
        <span>{$t('mcp.mooseLua')}</span>
        <input bind:value={form.mooseLua} placeholder="D:\DCS Mod\Tech\Moose.lua" spellcheck="false" />
      </label>
      <p class="hint">{$t('mcp.mooseHint')}</p>
    </section>

    <section class="card">
      <div class="card-head">
        <h3>{$t('mcp.template')}</h3>
        <button class="link" on:click={resetTemplate}>{$t('mcp.reset')}</button>
      </div>
      <label class="preset">
        <span>{$t('mcp.preset')}</span>
        <select bind:value={presetId} on:change={applyPreset}>
          {#each data.templates ?? [] as preset (preset.id)}
            <option value={preset.id}>{preset.label}</option>
          {/each}
          <option value="custom">{$t('mcp.custom')}</option>
        </select>
      </label>
      <p class="hint">{$t('mcp.templateHint')}</p>
      <textarea bind:value={form.template} on:input={() => (presetId = 'custom')} spellcheck="false" rows="14"></textarea>
    </section>

    <section class="card">
      <div class="card-head">
        <h3>{$t('mcp.preview')}</h3>
        <button class="link" on:click={copyRendered}>{copied ? $t('mcp.copied') : $t('mcp.copy')}</button>
      </div>
      <pre>{render(form.template)}</pre>
    </section>

    <div class="actions">
      <button class="primary" on:click={save} disabled={saving}>
        {saving ? $t('mcp.saving') : $t('mcp.save')}
      </button>
      {#if saved}<span class="ok">{$t('mcp.saved')}</span>{/if}
    </div>
  {/if}
</section>

<style>
  .mcp { display: flex; flex-direction: column; gap: 0.65rem; padding: 0.9rem 1rem; height: 100%; overflow-y: auto; }
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: 0.6rem; }
  h2 { margin: 0; font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); }
  header p { margin: 0.2rem 0 0; font-size: 0.8rem; }
  h3 { margin: 0; font-size: 0.78rem; }
  .muted { color: var(--muted); }
  .error { color: var(--red, #e06c75); font-size: 0.8rem; }
  .ok { color: #3fb950; font-size: 0.78rem; }
  .hint { color: var(--muted); font-size: 0.74rem; margin: 0.35rem 0 0.5rem; }
  .refresh, .link { padding: 0.28rem 0.6rem; font-size: 0.76rem; color: var(--muted); background: var(--bg); border: 1px solid var(--border); border-radius: 6px; cursor: pointer; }
  .link { border: 0; background: none; color: var(--blue); }
  .refresh:hover:not(:disabled), .link:hover:not(:disabled) { color: var(--text); border-color: var(--blue); }
  button:disabled { opacity: 0.5; cursor: default; }
  .card { background: var(--panel); border: 1px solid var(--border); border-radius: 8px; padding: 0.65rem 0.75rem; }
  .card-head { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }
  .preset { display: flex; align-items: center; gap: 0.5rem; margin-top: 0.45rem; font-size: 0.76rem; color: var(--muted); }
  .preset select { padding: 0.28rem 0.45rem; font-size: 0.76rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 5px; }
  .wide { display: flex; flex-direction: column; gap: 0.25rem; margin-top: 0.5rem; font-size: 0.74rem; color: var(--muted); }
  .wide input { padding: 0.3rem 0.45rem; font-size: 0.78rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 5px; }
  .status-row { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
  .toggle { display: flex; align-items: center; gap: 0.4rem; font-size: 0.8rem; }
  .status { padding: 0.05rem 0.4rem; border-radius: 999px; font-size: 0.68rem; color: #0b0f14; }
  .status.on { background: #3fb950; }
  .status.off { background: var(--muted); }
  .line { display: flex; gap: 0.5rem; align-items: baseline; margin: 0.35rem 0 0; font-size: 0.76rem; flex-wrap: wrap; }
  .label { color: var(--muted); min-width: 5rem; }
  code { font-size: 0.74rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 5px; padding: 0.1rem 0.3rem; }
  textarea { width: 100%; box-sizing: border-box; padding: 0.45rem 0.5rem; font-family: ui-monospace, SFMono-Regular, Consolas, monospace; font-size: 0.74rem; line-height: 1.4; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 6px; resize: vertical; }
  pre { margin: 0; padding: 0.55rem 0.6rem; overflow-x: auto; font-size: 0.72rem; line-height: 1.45; background: var(--bg); border: 1px solid var(--border); border-radius: 6px; }
  .actions { display: flex; align-items: center; gap: 0.6rem; }
  .primary { padding: 0.35rem 0.75rem; font-size: 0.78rem; color: #0b0f14; background: var(--blue); border: 1px solid var(--blue); border-radius: 6px; cursor: pointer; }
</style>
