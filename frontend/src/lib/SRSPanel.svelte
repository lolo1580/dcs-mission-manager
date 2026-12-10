<script>
  import { onMount } from 'svelte';
  import { get } from 'svelte/store';
  import { t } from './i18n.js';
  import {
    srsSettings, srsStatus, srsSaving, srsError, srsSaved,
    loadSRSSettings, saveSRSSettings, testSRSAnnouncement, simulateRange,
    KOKORO_VOICE_GROUPS, KOKORO_VOICE_IDS,
  } from './srs.js';

  let form = null;
  let simulation = null;
  let simulating = false;
  let simulateError = '';
  let bypassSrs = true;
  let audioUrl = '';
  let activeKind = 'bomb';

  function initForm(settings) {
    if (!settings) return;
    const savedVoice = settings.ttsVoice || '';
    const englishVoice = /^(af_|am_|bf_|bm_)/i.test(savedVoice);
    form = {
      enabled: !!settings.enabled,
      aiComment: settings.aiComment ?? true,
      exe: settings.exe ?? '',
      freq: settings.freq ?? '251.0',
      modulation: settings.modulation ?? 'AM',
      coalition: settings.coalition ?? 'red',
      port: settings.port ?? 5002,
      name: settings.name ?? 'DCS Manager Range',
      volume: settings.volume ?? 1,
      speed: settings.speed ?? 1,
      lang: englishVoice
        ? (String(settings.lang || '').toLowerCase().startsWith('en')
            ? settings.lang
            : (savedVoice.toLowerCase().startsWith('b') ? 'en-GB' : 'en-US'))
        : 'en-US',
      tts: settings.tts ?? 'native',
      ttsUrl: settings.ttsUrl ?? '',
      ttsToken: settings.ttsToken ?? '',
      ttsModel: settings.ttsModel ?? 'kokoro',
      ttsVoice: englishVoice ? savedVoice : 'am_adam',
      ttsVoiceCustom: '',
      ttsFormat: settings.ttsFormat ?? 'wav',
      llmUrl: settings.llmUrl ?? '',
      llmToken: settings.llmToken ?? '',
      llmModel: settings.llmModel ?? '',
      agentUrl: settings.agentUrl ?? '',
      agentToken: settings.agentToken ?? '',
      coalesce: settings.coalesce ?? 'aggregate',
      announce: settings.announce ?? 'all',
      trainingOnly: settings.trainingOnly ?? true,
    };
  }

  onMount(async () => {
    await loadSRSSettings();
    initForm(get(srsSettings));
  });

  async function save() {
    if (!form) return;
    const { ttsVoiceCustom, ...rest } = form;
    const voice = (ttsVoiceCustom || '').trim() || form.ttsVoice;
    const saved = await saveSRSSettings({
      ...rest,
      enabled: !!form.enabled,
      aiComment: !!form.aiComment,
      ttsVoice: voice,
    });
    if (saved) initForm(get(srsSettings));
  }

  function onVoiceChange() {
    form.ttsVoiceCustom = '';
    const voice = (form.ttsVoice || '').toLowerCase();
    if (voice.startsWith('bf_') || voice.startsWith('bm_')) {
      form.lang = 'en-GB';
    } else if (voice.startsWith('af_') || voice.startsWith('am_')) {
      form.lang = 'en-US';
    }
  }

  async function simulate(kind) {
    activeKind = kind;
    simulating = true;
    simulateError = '';
    simulation = null;
    audioUrl = '';
    try {
      const result = await simulateRange(kind, bypassSrs);
      simulation = result;
      if (result.audioBase64) {
        audioUrl = `data:${result.audioMime || 'audio/wav'};base64,${result.audioBase64}`;
      }
    } catch (error) {
      simulateError = error.message;
    } finally {
      simulating = false;
    }
  }

  function num(value) {
    return Number(value || 0).toLocaleString();
  }
</script>

<div class="srs-settings">
  <header>
    <h2>{$t('srs.title')}</h2>
    <p class="muted">{$t('srs.subtitle')}</p>
  </header>

  {#if $srsError}
    <p class="error">{$t('srs.error')} {$srsError}</p>
  {/if}
  {#if $srsSaved}
    <p class="ok">{$t('srs.saved')}</p>
  {/if}

  {#if form}
    <section class="card">
      <h3>{$t('srs.general')}</h3>
      <div class="checks">
        <label><input type="checkbox" bind:checked={form.enabled} /> {$t('srs.enabled')}</label>
        <label><input type="checkbox" bind:checked={form.aiComment} /> {$t('srs.aiComment')}</label>
        <label><input type="checkbox" bind:checked={form.trainingOnly} /> {$t('srs.trainingOnly')}</label>
      </div>
      <label class="wide">
        <span>{$t('srs.exe')}</span>
        <input bind:value={form.exe} placeholder="C:\Program Files\DCS-SimpleRadio-Standalone\DCS-SR-ExternalAudio.exe" />
      </label>
    </section>

    <section class="card">
      <h3>{$t('srs.radio')}</h3>
      <div class="grid">
        <label><span>{$t('srs.freq')}</span><input bind:value={form.freq} /></label>
        <label>
          <span>{$t('srs.modulation')}</span>
          <select bind:value={form.modulation}><option>AM</option><option>FM</option></select>
        </label>
        <label>
          <span>{$t('srs.coalition')}</span>
          <select bind:value={form.coalition}>
            <option value="red">{$t('srs.red')}</option>
            <option value="blue">{$t('srs.blue')}</option>
            <option value="spectators">{$t('srs.spectators')}</option>
          </select>
        </label>
        <label><span>{$t('srs.port')}</span><input type="number" bind:value={form.port} /></label>
        <label><span>{$t('srs.name')}</span><input bind:value={form.name} /></label>
        <label><span>{$t('srs.volume')}</span><input type="number" step="0.05" min="0" max="1" bind:value={form.volume} /></label>
        <label>
          <span>{$t('srs.coalesce')}</span>
          <select bind:value={form.coalesce}>
            <option value="aggregate">aggregate</option>
            <option value="latest">latest</option>
            <option value="off">off</option>
          </select>
        </label>
        <label>
          <span>{$t('srs.announce')}</span>
          <select bind:value={form.announce}>
            <option value="all">all</option>
            <option value="scored">scored</option>
            <option value="poor">poor</option>
          </select>
        </label>
      </div>
    </section>

    <section class="card">
      <h3>{$t('srs.voice')}</h3>
      <div class="grid">
        <label>
          <span>{$t('srs.tts')}</span>
          <select bind:value={form.tts}>
            <option value="http">http (Kokoro)</option>
            <option value="native">native (Windows)</option>
            <option value="external">external</option>
            <option value="off">off</option>
          </select>
        </label>
        <label><span>{$t('srs.ttsModel')}</span><input bind:value={form.ttsModel} /></label>
        <label>
          <span>{$t('srs.ttsVoice')}</span>
          <select bind:value={form.ttsVoice} on:change={onVoiceChange}>
            {#each KOKORO_VOICE_GROUPS as group}
              <optgroup label={group.label}>
                {#each group.voices as voice}
                  <option value={voice.id}>{voice.label}</option>
                {/each}
              </optgroup>
            {/each}
            {#if form.ttsVoice && !KOKORO_VOICE_IDS.has(form.ttsVoice)}
              <option value={form.ttsVoice}>{form.ttsVoice} (custom)</option>
            {/if}
          </select>
        </label>
        <label>
          <span>{$t('srs.ttsVoiceCustom')}</span>
          <input bind:value={form.ttsVoiceCustom} placeholder={$t('srs.ttsVoiceCustomHint')} />
        </label>
        <label><span>{$t('srs.ttsFormat')}</span><input bind:value={form.ttsFormat} /></label>
        <label class="wide"><span>{$t('srs.ttsUrl')}</span><input bind:value={form.ttsUrl} placeholder="http://<IP_KELLERFLIX>:8880/v1/audio/speech" /></label>
        <label class="wide"><span>{$t('srs.ttsToken')}</span><input type="password" bind:value={form.ttsToken} /></label>
        <p class="hint wide">{$t('srs.voiceHint')}</p>
      </div>
    </section>

    <section class="card">
      <h3>{$t('srs.llm')}</h3>
      <div class="grid">
        <label class="wide"><span>{$t('srs.llmUrl')}</span><input bind:value={form.llmUrl} placeholder="http://<IP_KELLERFLIX>:4000/v1" /></label>
        <label><span>{$t('srs.llmModel')}</span><input bind:value={form.llmModel} placeholder="nemotron-mini:4b" /></label>
        <label><span>{$t('srs.llmToken')}</span><input type="password" bind:value={form.llmToken} /></label>
        <label><span>{$t('srs.lang')}</span><input bind:value={form.lang} placeholder="fr-FR" /></label>
      </div>
    </section>

    <section class="card">
      <h3>{$t('srs.agent')}</h3>
      <p class="hint">{$t('srs.agentHint')}</p>
      <div class="grid">
        <label class="wide"><span>{$t('srs.agentUrl')}</span><input bind:value={form.agentUrl} placeholder="http://<WINDOWS>:7782" /></label>
        <label class="wide"><span>{$t('srs.agentToken')}</span><input type="password" bind:value={form.agentToken} /></label>
      </div>
    </section>

    <div class="actions">
      <button class="primary" on:click={save} disabled={$srsSaving}>
        {$srsSaving ? $t('srs.saving') : $t('srs.save')}
      </button>
      <button on:click={testSRSAnnouncement} disabled={!form.enabled}>{$t('srs.test')}</button>
    </div>
  {/if}

  <section class="card simulate">
    <h3>{$t('sim.title')}</h3>
    <p class="hint">{$t('sim.hint')}</p>
    <label class="checks">
      <input type="checkbox" bind:checked={bypassSrs} />
      {$t('sim.bypass')}
    </label>
    <div class="actions">
      <button
        class:primary={activeKind === 'bomb'}
        aria-pressed={activeKind === 'bomb'}
        on:click={() => simulate('bomb')}
        disabled={simulating}
      >
        {$t('sim.bomb')}
      </button>
      <button
        class:primary={activeKind === 'rocket'}
        aria-pressed={activeKind === 'rocket'}
        on:click={() => simulate('rocket')}
        disabled={simulating}
      >
        {$t('sim.rocket')}
      </button>
      <button
        class:primary={activeKind === 'gun'}
        aria-pressed={activeKind === 'gun'}
        on:click={() => simulate('gun')}
        disabled={simulating}
      >
        {$t('sim.gun')}
      </button>
    </div>
    {#if simulating}<p class="hint">{$t('sim.running')}</p>{/if}
    {#if simulateError}<p class="error">{$t('sim.error')} {simulateError}</p>{/if}
    {#if simulation}
      <ol class="stages">
        {#each simulation.stages as stage}
          <li class:failed={!stage.ok && !stage.skipped}>
            <span class="stage-name">{stage.name}</span>
            <span class={`badge ${stage.skipped ? 'skip' : stage.ok ? 'ok' : 'ko'}`}>
              {stage.skipped ? $t('sim.skipped') : stage.ok ? 'OK' : 'KO'}
            </span>
            <span class="latency">{stage.latencyMs} ms</span>
            <span class="detail">{stage.detail}</span>
            {#if stage.tokensIn || stage.tokensOut}
              <span class="tokens">{stage.tokensIn}+{stage.tokensOut}</span>
            {/if}
          </li>
        {/each}
      </ol>
      {#if audioUrl}
        <audio controls src={audioUrl}></audio>
      {/if}
    {/if}
  </section>

  {#if $srsStatus}
    <section class="card status">
      <h3>{$t('srs.status')}</h3>
      <dl>
        <div><dt>{$t('srs.enabled')}</dt><dd>{$srsStatus.enabled ? $t('srs.yes') : $t('srs.no')}</dd></div>
        <div><dt>{$t('srs.voice')}</dt><dd>{$srsStatus.tts}{$srsStatus.voice ? ` · ${$srsStatus.voice}` : ''}</dd></div>
        <div><dt>{$t('srs.exe')}</dt><dd>{$srsStatus.exeFound ? $t('srs.found') : $t('srs.missing')}</dd></div>
        <div><dt>{$t('srs.spoken')}</dt><dd>{num($srsStatus.spoken)}</dd></div>
        <div><dt>{$t('srs.failed')}</dt><dd>{num($srsStatus.failed)}</dd></div>
        <div><dt>{$t('srs.agent')}</dt><dd>{$srsStatus.agent || $t('srs.local')}</dd></div>
      </dl>
      {#if $srsStatus.lastError}<p class="error">{$srsStatus.lastError}</p>{/if}
    </section>
  {/if}
</div>

<style>
  .srs-settings { padding: 0.9rem 1rem; overflow-y: auto; height: 100%; display: flex; flex-direction: column; gap: 0.65rem; }
  header h2 { margin: 0; font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); }
  header p { margin: 0.2rem 0 0; font-size: 0.8rem; }
  h3 { margin: 0 0 0.45rem; font-size: 0.78rem; }
  .muted, .hint { color: var(--muted); }
  .hint { font-size: 0.76rem; margin: 0 0 0.4rem; }
  .error { color: var(--red, #e06c75); font-size: 0.8rem; }
  .ok { color: #3fb950; font-size: 0.8rem; }
  .card { background: var(--panel, var(--bg)); border: 1px solid var(--border); border-radius: 8px; padding: 0.65rem 0.75rem; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 0.5rem; }
  .grid .hint { grid-column: 1 / -1; margin: 0; }
  label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.72rem; color: var(--muted); }
  label.wide { grid-column: 1 / -1; }
  .checks { display: flex; flex-wrap: wrap; gap: 1rem; margin-bottom: 0.5rem; }
  .checks label { flex-direction: row; align-items: center; gap: 0.35rem; }
  input, select { padding: 0.3rem 0.45rem; font-size: 0.78rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 5px; }
  .actions { display: flex; gap: 0.5rem; }
  button { padding: 0.35rem 0.75rem; font-size: 0.78rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 6px; cursor: pointer; }
  button.primary { background: var(--blue); border-color: var(--blue); color: #0b0f14; }
  button:disabled { opacity: 0.5; cursor: default; }
  .status dl { display: grid; grid-template-columns: repeat(auto-fit, minmax(150px, 1fr)); gap: 0.45rem; margin: 0; }
  .status dt { font-size: 0.7rem; color: var(--muted); }
  .status dd { margin: 0; font-size: 0.8rem; overflow-wrap: anywhere; }
  .simulate audio { width: 100%; margin-top: 0.55rem; }
  .stages { list-style: none; margin: 0.55rem 0 0; padding: 0; display: flex; flex-direction: column; gap: 0.25rem; }
  .stages li { display: grid; grid-template-columns: 70px 45px 70px 1fr auto; gap: 0.35rem; align-items: baseline; font-size: 0.75rem; padding: 0.25rem 0; border-bottom: 1px solid var(--border); }
  .stages li.failed { color: var(--red, #e06c75); }
  .stage-name { font-weight: 600; text-transform: uppercase; font-size: 0.68rem; }
  .badge { font-size: 0.65rem; padding: 0.05rem 0.3rem; border-radius: 999px; text-align: center; color: #0b0f14; }
  .badge.ok { background: #3fb950; }
  .badge.ko { background: #f85149; }
  .badge.skip { background: #8b949e; }
  .latency { color: var(--muted); font-variant-numeric: tabular-nums; }
  .detail { overflow-wrap: anywhere; color: var(--muted); }
  .tokens { color: var(--blue); font-size: 0.68rem; }
</style>
