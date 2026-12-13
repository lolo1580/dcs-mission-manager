<script>
  import { onMount } from 'svelte';
  import { t } from './i18n.js';
  import {
    landingDays, landingAirfield, landingOverview, landingRecent, landingLatest,
    landingEnabled, landingLoading, landingError, landingSimulation, landingSimulating,
    loadLandings, simulateLanding, resetLandingFilters,
  } from './landing.js';

  const GRADES = ['excellent', 'good', 'fair', 'poor', 'hard'];
  const GRADE_KEY = {
    excellent: 'landing.g.excellent',
    good: 'landing.g.good',
    fair: 'landing.g.fair',
    poor: 'landing.g.poor',
    hard: 'landing.g.hard',
  };
  const PERIODS = [30, 90, 365, 0];

  onMount(loadLandings);

  function num(value, digits = 0) {
    return Number(value || 0).toLocaleString(undefined, { maximumFractionDigits: digits });
  }

  function moment(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleString();
  }

  function gradeKey(grade) {
    return GRADE_KEY[grade] ?? 'landing.g.none';
  }
</script>

<div class="landing-page">
  <header>
    <div>
      <h2>{$t('landing.title')}</h2>
      <p class="muted">{$t('landing.subtitle')}</p>
    </div>
    <div class="actions">
      <button class="refresh" on:click={loadLandings} disabled={$landingLoading}>
        {$landingLoading ? $t('landing.loading') : $t('landing.refresh')}
      </button>
    </div>
  </header>

  {#if $landingError}<p class="error">{$t('landing.error')} {$landingError}</p>{/if}
  {#if !$landingEnabled}
    <p class="empty">{$t('landing.disabled')}</p>
  {:else}
    <section class="filters">
      <label>
        <span>{$t('landing.airfield')}</span>
        <input bind:value={$landingAirfield} placeholder="Kutaisi" on:keydown={(e) => e.key === 'Enter' && loadLandings()} />
      </label>
      <label>
        <span>{$t('landing.period')}</span>
        <select bind:value={$landingDays} on:change={loadLandings}>
          {#each PERIODS as days}
            <option value={days}>{days === 0 ? $t('landing.allTime') : $t('landing.lastDays', { days })}</option>
          {/each}
        </select>
      </label>
      <button class="link" on:click={() => { resetLandingFilters(); loadLandings(); }}>{$t('landing.reset')}</button>
    </section>

    {#if $landingOverview}
      <section class="kpis">
        <div class="kpi"><span class="value">{$landingOverview.landings}</span><span class="label">{$t('landing.total')}</span></div>
        <div class="kpi"><span class="value">{num($landingOverview.averageScore)}</span><span class="label">{$t('landing.averageScore')}</span></div>
        <div class="kpi"><span class="value">{num($landingOverview.averageSinkFpm)}</span><span class="label">{$t('landing.averageSink')}</span></div>
        <div class="kpi"><span class="value">{$landingOverview.bestScore}</span><span class="label">{$t('landing.best')}</span></div>
      </section>

      <div class="columns">
        <section class="card last">
          <h3>{$t('landing.latest')}</h3>
          {#if $landingLatest}
            <div class="last-head">
              <strong>#{$landingLatest.score} · {$t(gradeKey($landingLatest.grade))}</strong>
              <span class={`badge ${$landingLatest.grade}`}>{$t(gradeKey($landingLatest.grade))}</span>
            </div>
            <p class="meta">
              {$landingLatest.airfield || '—'} · {$landingLatest.aircraft || '—'} · {moment($landingLatest.realTs)}
              {#if $landingLatest.training}<span class="badge training">{$t('training.badge')}</span>{/if}
            </p>
            <div class="last-stats">
              <span><b>{num($landingLatest.sinkFpm)}</b>ft/min</span>
              <span><b>{num(Math.abs($landingLatest.rollDeg), 1)}°</b>{$t('landing.roll')}</span>
              <span><b>{num($landingLatest.pitchDeg, 1)}°</b>{$t('landing.pitch')}</span>
              <span><b>{num($landingLatest.speedMps, 0)}</b>m/s</span>
            </div>
          {:else}
            <p class="muted">{$t('landing.noData')}</p>
          {/if}
        </section>

        <section class="card">
          <h3>{$t('landing.grades')}</h3>
          <ul class="grades">
            {#each GRADES as grade}
              <li class:zero={!$landingOverview.grades[grade]}>
                <span class={`dot ${grade}`}></span>
                <span class="name">{$t(gradeKey(grade))}</span>
                <span class="value">{num($landingOverview.grades[grade])}</span>
              </li>
            {/each}
          </ul>
        </section>

        <section class="card simulate">
          <h3>{$t('landing.test')}</h3>
          <p class="hint">{$t('landing.testHint')}</p>
          <button class="primary" on:click={() => simulateLanding()} disabled={$landingSimulating}>
            {$landingSimulating ? $t('landing.simulating') : $t('landing.simulate')}
          </button>
          {#if $landingSimulation?.landing}
            <p class="ok">{$t('landing.simulated', {
              score: $landingSimulation.landing.score,
              grade: $t(gradeKey($landingSimulation.landing.grade)),
            })}</p>
          {/if}
        </section>
      </div>

      <section class="card">
        <div class="card-head"><h3>{$t('landing.recent')}</h3></div>
        {#if $landingRecent.length === 0}
          <p class="muted">{$t('landing.noData')}</p>
        {:else}
          <div class="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>{$t('landing.date')}</th>
                  <th>{$t('landing.airfield')}</th>
                  <th>{$t('landing.aircraft')}</th>
                  <th class="right">{$t('landing.sink')}</th>
                  <th class="right">{$t('landing.roll')}</th>
                  <th class="right">{$t('landing.pitch')}</th>
                  <th class="right">{$t('landing.speed')}</th>
                  <th class="right">{$t('landing.score')}</th>
                  <th>{$t('landing.grade')}</th>
                </tr>
              </thead>
              <tbody>
                {#each $landingRecent as item (item.id)}
                  <tr>
                    <td class="muted">{moment(item.realTs)}</td>
                    <td>{item.airfield || '—'}{#if item.training}<span class="badge training">{$t('training.badge')}</span>{/if}</td>
                    <td>{item.aircraft || '—'}</td>
                    <td class="right">{num(item.sinkFpm)}</td>
                    <td class="right">{num(Math.abs(item.rollDeg), 1)}°</td>
                    <td class="right">{num(item.pitchDeg, 1)}°</td>
                    <td class="right">{num(item.speedMps, 0)}</td>
                    <td class="right">{item.score}</td>
                    <td><span class={`badge ${item.grade}`}>{$t(gradeKey(item.grade))}</span></td>
                  </tr>
                {/each}
              </tbody>
            </table>
          </div>
        {/if}
      </section>
    {/if}
  {/if}
</div>

<style>
  .landing-page { display: flex; flex-direction: column; gap: 0.75rem; padding: 0.9rem 1rem; height: 100%; overflow-y: auto; }
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: 0.6rem; }
  h2 { margin: 0; font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.06em; color: var(--muted); }
  header p { margin: 0.2rem 0 0; font-size: 0.8rem; }
  h3 { margin: 0 0 0.45rem; font-size: 0.78rem; }
  .muted { color: var(--muted); }
  .error { color: var(--red, #e06c75); font-size: 0.8rem; }
  .ok { color: #3fb950; font-size: 0.78rem; }
  .hint { color: var(--muted); font-size: 0.74rem; margin: 0 0 0.5rem; }
  .empty { color: var(--muted); padding: 1rem; text-align: center; }
  .refresh, .link { padding: 0.28rem 0.6rem; font-size: 0.76rem; color: var(--muted); background: var(--bg); border: 1px solid var(--border); border-radius: 6px; cursor: pointer; }
  .link { border: 0; background: none; color: var(--blue); }
  .refresh:hover:not(:disabled), .link:hover:not(:disabled) { color: var(--text); border-color: var(--blue); }
  .refresh:disabled, .link:disabled, button:disabled { opacity: 0.5; cursor: default; }
  .filters { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 0.5rem; align-items: end; }
  .filters label { display: flex; flex-direction: column; gap: 0.2rem; font-size: 0.72rem; color: var(--muted); }
  .filters input, .filters select { padding: 0.3rem 0.45rem; font-size: 0.78rem; color: var(--text); background: var(--bg); border: 1px solid var(--border); border-radius: 5px; }
  .kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: 0.5rem; }
  .kpi { background: var(--panel); border: 1px solid var(--border); border-radius: 8px; padding: 0.55rem 0.65rem; display: flex; flex-direction: column; gap: 0.15rem; }
  .kpi .value { font-size: 1.2rem; font-weight: 600; }
  .kpi .label { font-size: 0.7rem; color: var(--muted); text-transform: uppercase; letter-spacing: 0.04em; }
  .columns { display: grid; grid-template-columns: repeat(auto-fit, minmax(250px, 1fr)); gap: 0.6rem; }
  .card { background: var(--panel); border: 1px solid var(--border); border-radius: 8px; padding: 0.65rem 0.75rem; }
  .last-head { display: flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; }
  .last-head strong { font-size: 1rem; }
  .last-stats { display: flex; gap: 1rem; margin-top: 0.45rem; flex-wrap: wrap; color: var(--muted); font-size: 0.7rem; }
  .last-stats span { display: flex; flex-direction: column; }
  .last-stats b { color: var(--text); font-size: 0.95rem; font-variant-numeric: tabular-nums; }
  .grades { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 0.3rem; }
  .grades li { display: grid; grid-template-columns: auto 1fr auto; gap: 0.45rem; align-items: center; font-size: 0.76rem; }
  .grades li.zero { opacity: 0.45; }
  .dot { width: 8px; height: 8px; border-radius: 50%; background: var(--border); }
  .dot.excellent { background: #3fb950; } .dot.good { background: #58a6ff; } .dot.fair { background: #d29922; } .dot.poor { background: #db6d28; } .dot.hard { background: #f85149; }
  .simulate .primary { padding: 0.35rem 0.7rem; font-size: 0.78rem; color: #0b0f14; background: var(--blue); border: 1px solid var(--blue); border-radius: 6px; cursor: pointer; }
  .table-wrap { overflow-x: auto; }
  table { width: 100%; border-collapse: collapse; font-size: 0.76rem; }
  th, td { padding: 0.3rem 0.35rem; border-bottom: 1px solid var(--border); text-align: left; white-space: nowrap; }
  th { color: var(--muted); font-weight: 500; font-size: 0.7rem; text-transform: uppercase; letter-spacing: 0.03em; }
  .right { text-align: right; font-variant-numeric: tabular-nums; }
  .badge { padding: 0.05rem 0.35rem; border-radius: 999px; font-size: 0.68rem; color: #0b0f14; }
  .badge.excellent { background: #3fb950; } .badge.good { background: #58a6ff; } .badge.fair { background: #d29922; } .badge.poor { background: #db6d28; } .badge.hard { background: #f85149; }
  .badge.training { margin-left: 0.35rem; background: var(--border); color: var(--text); font-weight: 500; }
</style>
