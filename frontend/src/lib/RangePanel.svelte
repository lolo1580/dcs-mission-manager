<script>
  import { onMount } from 'svelte';
  import { t, lang } from './i18n.js';
  import {
    rangeAircraft, rangeWeapon, rangePilot, rangeDays,
    rangeAutoRefresh, rangeRevision,
    rangeOverview, rangeGroups, rangePasses, rangeSessions, rangeBias, rangeAIUsage,
    rangeEnabled, rangeLoading, rangeError,
    rangeStatus, rangeTesting, rangeTestResult,
    loadRange, loadRangeStatus, loadDebrief, simulateRangePass, resetRangeFilters,
  } from './range.js';

  let debrief = null;
  let debriefLoading = false;
  let debriefError = '';

  // Auto-refresh: one debounced reload after a pass event (a rocket salvo emits
  // many events), a 30-second fallback poll, and a reload when the tab becomes
  // visible again. The checkbox turns all three off.
  let refreshTimer = null;
  let pollTimer = null;
  let lastRevision = 0;

  function scheduleRefresh() {
    if (refreshTimer) clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => {
      refreshTimer = null;
      loadRange();
      loadRangeStatus();
    }, 600);
  }

  const GRADES = ['excellent', 'good', 'fair', 'poor', 'miss'];
  const QUALITY_KEY = {
    excellent: 'range.q.excellent',
    good: 'range.q.good',
    fair: 'range.q.fair',
    poor: 'range.q.poor',
    miss: 'range.q.miss',
  };
  const KIND_KEY = { bomb: 'range.bomb', rocket: 'range.rocket', gun: 'range.gun' };

  // Bound stores are written on every keystroke; reload explicitly so a
  // half-typed aircraft name does not fire a request per character.
  const PERIODS = [7, 30, 90, 365, 0];

  onMount(() => {
    loadRange();
    loadRangeStatus();
    pollTimer = setInterval(() => {
      if ($rangeAutoRefresh && !document.hidden) {
        loadRange();
        loadRangeStatus();
      }
    }, 30000);
    const onVisible = () => {
      if ($rangeAutoRefresh && !document.hidden) {
        loadRange();
        loadRangeStatus();
      }
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      if (pollTimer) clearInterval(pollTimer);
      if (refreshTimer) clearTimeout(refreshTimer);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  $: if ($rangeAutoRefresh && $rangeRevision !== lastRevision) {
    lastRevision = $rangeRevision;
    scheduleRefresh();
  }

  async function generate() {
    debriefLoading = true;
    debriefError = '';
    try {
      debrief = await loadDebrief($lang);
    } catch (error) {
      debriefError = error.message;
    } finally {
      debriefLoading = false;
    }
  }

  function num(value, digits = 0) {
    return Number(value || 0).toLocaleString(undefined, { maximumFractionDigits: digits });
  }

  function moment(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleString();
  }

  // Radio clock is relative to the attack heading, not an absolute bearing.
  function clock(pass) {
    const relative = (pass.bearingDeg || 0) - (pass.headingDeg || 0);
    const hour = Math.round(relative / 30) % 12;
    return hour <= 0 ? hour + 12 : hour;
  }

  $: overview = $rangeOverview;
  $: grades = overview?.grades ?? {};
  $: maxCep = Math.max(1, ...$rangeGroups.filter((g) => g.scoredPasses > 0).map((g) => g.cepM));
  $: verdictLong = $rangeBias?.longShort === 'long'
    ? $t('range.verdictLong')
    : $rangeBias?.longShort === 'short' ? $t('range.verdictShort') : $t('range.verdictCentered');
  $: verdictSide = $rangeBias?.leftRight === 'right'
    ? $t('range.verdictRight')
    : $rangeBias?.leftRight === 'left' ? $t('range.verdictLeft') : $t('range.verdictCentered');
</script>

<div class="range">
  <header>
    <div>
      <h2>{$t('range.title')}</h2>
      <p class="muted">{$t('range.subtitle')}</p>
    </div>
    <div class="actions">
      <label class="auto" title={$t('range.autoHint')}>
        <input
          type="checkbox"
          bind:checked={$rangeAutoRefresh}
          on:change={() => { if ($rangeAutoRefresh) loadRange(); }}
        />
        {$t('range.auto')}
      </label>
      <button class="refresh" on:click={() => loadRange()} disabled={$rangeLoading}>
        {$rangeLoading ? $t('range.loading') : $t('range.refresh')}
      </button>
    </div>
  </header>

  {#if $rangeError}
    <p class="error">{$t('range.error')} {$rangeError}</p>
  {/if}

  <section class="card ingestion">
    <div class="card-head">
      <h3>{$t('range.ingestStatus')}</h3>
      <button class="link" on:click={loadRangeStatus}>{$t('range.refresh')}</button>
    </div>
    {#if $rangeStatus}
      <dl class="status-grid">
        <div><dt>{$t('range.listener')}</dt><dd>{$rangeStatus.enabled ? ($rangeStatus.ingest?.listening ? $t('range.listening') : $t('range.stopped')) : $t('range.disabled')}</dd></div>
        <div><dt>{$t('range.address')}</dt><dd>{$rangeStatus.ingest?.addr || '—'}</dd></div>
        <div><dt>{$t('range.received')}</dt><dd>{num($rangeStatus.ingest?.received)}</dd></div>
        <div><dt>{$t('range.accepted')}</dt><dd>{num($rangeStatus.ingest?.accepted)}</dd></div>
        <div><dt>{$t('range.invalid')}</dt><dd>{num($rangeStatus.ingest?.invalid)}</dd></div>
        <div><dt>{$t('range.dropped')}</dt><dd>{num($rangeStatus.ingest?.dropped)}</dd></div>
        <div><dt>{$t('range.lastPass')}</dt><dd>{$rangeStatus.ingest?.lastPassAt ? moment($rangeStatus.ingest.lastPassAt) : $t('range.never')}</dd></div>
      </dl>
      {#if $rangeStatus.ingest?.lastError}
        <p class="error">{$t('range.lastError')} {$rangeStatus.ingest.lastError}</p>
      {/if}
    {:else}
      <p class="muted">{$t('range.statusUnavailable')}</p>
    {/if}
    <div class="test-row">
      <button class="refresh" on:click={simulateRangePass} disabled={$rangeTesting}>
        {$rangeTesting ? $t('range.testing') : $t('range.test')}
      </button>
      {#if $rangeTestResult?.error}
        <span class="error">{$t('range.testFailed')} {$rangeTestResult.error}</span>
      {:else if $rangeTestResult?.pass}
        <span class="ok">{$t('range.testOk', {
          distance: num($rangeTestResult.pass.distanceM, 0),
          quality: $t(QUALITY_KEY[$rangeTestResult.pass.quality] ?? 'range.q.none'),
        })}</span>
      {/if}
    </div>
  </section>

  {#if !$rangeEnabled}
    <p class="empty">{$t('range.disabled')}</p>
  {:else}
    <section class="filters">
      <label>
        <span>{$t('range.aircraft')}</span>
        <input bind:value={$rangeAircraft} placeholder="FA-18C_hornet" on:keydown={(e) => e.key === 'Enter' && loadRange()} />
      </label>
      <label>
        <span>{$t('range.weapon')}</span>
        <select bind:value={$rangeWeapon} on:change={() => loadRange()}>
          <option value="">{$t('range.all')}</option>
          <option value="bomb">{$t('range.bomb')}</option>
          <option value="rocket">{$t('range.rocket')}</option>
          <option value="gun">{$t('range.gun')}</option>
        </select>
      </label>
      <label>
        <span>{$t('range.pilot')}</span>
        <input bind:value={$rangePilot} placeholder="Cellar" on:keydown={(e) => e.key === 'Enter' && loadRange()} />
      </label>
      <label>
        <span>{$t('range.period')}</span>
        <select bind:value={$rangeDays} on:change={() => loadRange()}>
          {#each PERIODS as days}
            <option value={days}>{days === 0 ? $t('range.allTime') : $t('range.lastDays', { days })}</option>
          {/each}
        </select>
      </label>
      <button class="link" on:click={() => { resetRangeFilters(); loadRange(); }}>{$t('range.reset')}</button>
    </section>

    {#if overview}
      <section class="kpis">
        <div class="kpi">
          <span class="value">{num(overview.sessions)}</span>
          <span class="label">{$t('range.sessions')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.passes)}</span>
          <span class="label">{$t('range.passes')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.cep50M ?? overview.cepM, 0)} m</span>
          <span class="label">{$t('range.cep50')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.cep90M, 0)} m</span>
          <span class="label">{$t('range.cep90')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.meanDistanceM, 0)} m</span>
          <span class="label">{$t('range.meanDistance')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.hitPct, 1)} %</span>
          <span class="label">{$t('range.hitPct')}</span>
        </div>
        <div class="kpi">
          <span class="value">{num(overview.gunPct, 1)} %</span>
          <span class="label">{$t('range.gunPct')}</span>
        </div>
      </section>

      <div class="columns">
        <section class="card">
          <h3>{$t('range.cepByAircraft')}</h3>
          {#if $rangeGroups.length === 0}
            <p class="muted">{$t('range.noData')}</p>
          {:else}
            <ul class="bars">
              {#each $rangeGroups as group}
                {#if group.scoredPasses > 0}
                  <li>
                    <span class="name" title={group.key}>{group.key || '—'}</span>
                    <span class="bar"><span style={`width:${Math.max(2, (group.cepM / maxCep) * 100)}%`}></span></span>
                    <span class="value">{num(group.cepM, 0)} m</span>
                  </li>
                {/if}
              {/each}
            </ul>
          {/if}
        </section>

        <section class="card">
          <h3>{$t('range.grades')}</h3>
          <ul class="grades">
            {#each GRADES as grade}
              <li class:empty={!grades[grade]}>
                <span class={`dot ${grade}`}></span>
                <span class="name">{$t(QUALITY_KEY[grade])}</span>
                <span class="value">{num(grades[grade])}</span>
              </li>
            {/each}
          </ul>
        </section>

        <section class="card">
          <h3>{$t('range.bias')}</h3>
          {#if $rangeBias && $rangeBias.passes > 0}
            <p class="verdict">{verdictLong}</p>
            <p class="verdict">{verdictSide}</p>
            <dl class="bias">
              <div><dt>{$t('range.meanAlong')}</dt><dd>{num($rangeBias.meanAlongM, 0)} m</dd></div>
              <div><dt>{$t('range.meanCross')}</dt><dd>{num($rangeBias.meanCrossM, 0)} m</dd></div>
            </dl>
            {#if $rangeBias.byDive?.length}
              <ul class="buckets">
                {#each $rangeBias.byDive as bucket}
                  <li><span>{bucket.label}</span><span>{num(bucket.meanDistanceM, 0)} m</span></li>
                {/each}
              </ul>
            {/if}
          {:else}
            <p class="muted">{$t('range.noData')}</p>
          {/if}
        </section>
      </div>

      <section class="card">
        <div class="card-head">
          <h3>{$t('range.recentPasses')}</h3>
          <button class="link" on:click={generate} disabled={debriefLoading}>
            {debriefLoading ? $t('range.loading') : $t('range.debrief')}
          </button>
        </div>
        {#if $rangePasses.length === 0}
          <p class="muted">{$t('range.noData')}</p>
        {:else}
          <div class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{$t('range.time')}</th>
                  <th>{$t('range.kind')}</th>
                  <th>{$t('range.weaponCol')}</th>
                  <th>{$t('range.target')}</th>
                  <th class="right">{$t('range.distance')}</th>
                  <th class="right">{$t('range.release')}</th>
                  <th class="right">{$t('range.clock')}</th>
                  <th class="right">{$t('range.precision')}</th>
                  <th>{$t('range.quality')}</th>
                  <th>{$t('range.ai')}</th>
                </tr>
              </thead>
              <tbody>
                {#each $rangePasses as pass (pass.id)}
                  <tr>
                    <td class="muted">{moment(pass.realTs)}</td>
                    <td><span class={`kind ${pass.weaponKind}`}>{$t(KIND_KEY[pass.weaponKind] ?? 'range.kind')}</span></td>
                    <td>{pass.weaponName || '—'}</td>
                    <td>{pass.targetName || '—'}</td>
                    <td class="right">
                      {pass.weaponKind === 'gun' ? '-' : `${num(pass.distanceM, 0)} m`}
                    </td>
                    <td class="right">
                      {num(pass.altReleaseM, 0)} m · {num((pass.iasReleaseMs || 0) * 1.94384, 0)} kt{#if pass.diveAngleDeg > 0} · {num(pass.diveAngleDeg, 0)}°{/if}
                    </td>
                    <td class="right">{pass.weaponKind === 'gun' ? '-' : `${clock(pass)} h`}</td>
                    <td class="right">
                      {#if pass.weaponKind === 'gun'}
                        {num(pass.roundsHit)}/{num(pass.roundsFired)} · {num(pass.hitPct, 0)} %
                      {:else if pass.mils}
                        {num(pass.mils, 1)} mils
                      {:else}
                        -
                      {/if}
                    </td>
                    <td><span class={`grade ${pass.quality}`}>{$t(QUALITY_KEY[pass.quality] ?? 'range.q.none')}</span></td>
                    <td class="ai" title={pass.aiComment || ''}>
                      {pass.aiComment || '—'}
                      {#if pass.aiTokensIn || pass.aiTokensOut}
                        <span class="tokens" title={$t('range.aiTokens')}>{pass.aiTokensIn}+{pass.aiTokensOut}</span>
                      {/if}
                    </td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
        {#if debrief}
          <div class="debrief">
            <h4>{$t('range.debriefTitle')}</h4>
            <pre>{debrief.text}</pre>
          </div>
        {/if}
        {#if debriefError}
          <p class="error">{$t('range.error')} {debriefError}</p>
        {/if}
      </section>

      <section class="card">
        <h3>{$t('range.sessionList')}</h3>
        {#if $rangeSessions.length === 0}
          <p class="muted">{$t('range.noData')}</p>
        {:else}
          <ul class="sessions">
            {#each $rangeSessions as session}
              <li>
                <span class="name">
                  {session.name || session.uid}
                  {#if session.training}<span class="training-badge">{$t('training.badge')}</span>{/if}
                </span>
                <span class="muted">{session.aircraft || '—'} · {session.pilot || '—'}</span>
                <span class="muted">{moment(session.startedAt)}</span>
                <span>{session.passCount} {$t('range.passes')}</span>
              </li>
            {/each}
          </ul>
        {/if}
      </section>
    {/if}
  {/if}

    {#if $rangeAIUsage && $rangeAIUsage.calls > 0}
    <p class="hint">
      {$t('range.aiUsage', { calls: num($rangeAIUsage.calls), tokens: num($rangeAIUsage.totalTokens) })}
      {#if $rangeAIUsage.failures} · {$t('range.aiFailures', { count: num($rangeAIUsage.failures) })}{/if}
    </p>
  {/if}
</div>

<style>
  .range {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
    padding: 0.9rem 1rem;
    height: 100%;
    overflow-y: auto;
  }

  header {
    display: flex;
    justify-content: space-between;
    align-items: flex-start;
    gap: 0.6rem;
  }

  h2 {
    margin: 0;
    font-size: 0.8rem;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--muted);
  }

  header p {
    margin: 0.2rem 0 0;
    font-size: 0.8rem;
  }

  h3, h4 {
    margin: 0 0 0.45rem;
    font-size: 0.78rem;
    color: var(--text);
  }

  .muted { color: var(--muted); }
  .error { color: var(--red, #e06c75); font-size: 0.8rem; }
  .empty { color: var(--muted); padding: 1rem; text-align: center; }
  .hint { color: var(--muted); font-size: 0.76rem; margin: 0.2rem 0 0; }

  .actions { display: flex; align-items: center; gap: 0.55rem; }
  .auto {
    display: flex; align-items: center; gap: 0.3rem;
    font-size: 0.74rem; color: var(--muted); cursor: pointer;
  }
  .auto input { accent-color: var(--blue); }

  .refresh, .link {
    padding: 0.28rem 0.6rem;
    font-size: 0.76rem;
    color: var(--muted);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 6px;
    cursor: pointer;
  }
  .link { border: 0; background: none; color: var(--blue); }
  .refresh:hover:not(:disabled), .link:hover:not(:disabled) { color: var(--text); border-color: var(--blue); }
  .refresh:disabled, .link:disabled { opacity: 0.5; cursor: default; }

  .filters {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
    gap: 0.5rem;
    align-items: end;
  }

  .filters label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.72rem; color: var(--muted); }
  .filters input, .filters select {
    padding: 0.3rem 0.45rem;
    font-size: 0.78rem;
    color: var(--text);
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 5px;
  }

  .kpis {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
    gap: 0.5rem;
  }

  .kpi {
    background: var(--panel, var(--bg));
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 0.55rem 0.65rem;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .kpi .value { font-size: 1.15rem; font-weight: 600; color: var(--text); }
  .kpi .label { font-size: 0.7rem; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }

  .columns { display: grid; grid-template-columns: repeat(auto-fit, minmax(240px, 1fr)); gap: 0.6rem; }

  .card {
    background: var(--panel, var(--bg));
    border: 1px solid var(--border);
    border-radius: 8px;
    padding: 0.65rem 0.75rem;
  }

  .card-head { display: flex; justify-content: space-between; align-items: center; gap: 0.5rem; }

  .bars, .grades, .buckets, .sessions { list-style: none; margin: 0; padding: 0; }
  .bars li, .grades li, .buckets li {
    display: grid;
    grid-template-columns: minmax(80px, 1fr) 2fr auto;
    gap: 0.45rem;
    align-items: center;
    font-size: 0.76rem;
    padding: 0.15rem 0;
  }
  .grades li { grid-template-columns: auto 1fr auto; }
  .buckets li { grid-template-columns: 1fr auto; }

  .bars .name { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); }
  .bar { height: 7px; background: var(--bg); border-radius: 999px; overflow: hidden; }
  .bar span { display: block; height: 100%; background: var(--blue); border-radius: 999px; }
  .bars .value, .grades .value { color: var(--text); font-variant-numeric: tabular-nums; }

  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--border); }
  .dot.excellent, .grade.excellent { background: #3fb950; }
  .dot.good, .grade.good { background: #58a6ff; }
  .dot.fair, .grade.fair { background: #d29922; }
  .dot.poor, .grade.poor { background: #db6d28; }
  .dot.miss, .grade.miss { background: #f85149; }

  .verdict { margin: 0 0 0.3rem; font-size: 0.8rem; color: var(--text); }
  .bias { display: flex; gap: 1rem; margin: 0.35rem 0; }
  .bias div { display: flex; flex-direction: column; }
  .bias dt { font-size: 0.7rem; color: var(--muted); }
  .bias dd { margin: 0; font-size: 0.85rem; }

  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 0.76rem; }
  td.ai { max-width: 260px; white-space: normal; color: var(--muted); }
  .tokens { margin-left: 0.3rem; font-size: 0.65rem; color: var(--blue); }
  th, td { padding: 0.3rem 0.35rem; border-bottom: 1px solid var(--border); text-align: left; white-space: nowrap; }
  th { color: var(--muted); font-weight: 500; font-size: 0.7rem; text-transform: uppercase; letter-spacing: 0.03em; }
  .right { text-align: right; font-variant-numeric: tabular-nums; }

  .kind, .grade { padding: 0.05rem 0.35rem; border-radius: 999px; font-size: 0.68rem; color: #0b0f14; }
  .kind.bomb { background: #58a6ff; }
  .kind.rocket { background: #d29922; }
  .kind.gun { background: #bc8cff; }

  .debrief { margin-top: 0.5rem; border-top: 1px solid var(--border); padding-top: 0.5rem; }
  .debrief pre { white-space: pre-wrap; font-family: inherit; font-size: 0.8rem; color: var(--text); margin: 0; }

  .sessions { display: flex; flex-direction: column; gap: 0.25rem; }
  .sessions li {
    display: grid;
    grid-template-columns: minmax(120px, 1.4fr) 1fr 1fr auto;
    gap: 0.5rem;
    font-size: 0.76rem;
    padding: 0.2rem 0;
    border-bottom: 1px solid var(--border);
  }
  .sessions .name { color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sessions .training-badge { margin-left: 0.35rem; padding: 0.02rem 0.3rem; border-radius: 999px; background: var(--border); color: var(--muted); font-size: 0.62rem; text-transform: uppercase; }

  .ingestion { flex: 0 0 auto; }
  .status-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(130px, 1fr)); gap: 0.35rem 0.6rem; margin: 0 0 0.4rem; }
  .status-grid dt { font-size: 0.66rem; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  .status-grid dd { margin: 0; font-size: 0.8rem; font-variant-numeric: tabular-nums; }
  .test-row { display: flex; align-items: center; gap: 0.6rem; flex-wrap: wrap; }
  .ok { color: var(--green, #3fb950); font-size: 0.78rem; }

</style>
