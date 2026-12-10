<script>
  import { onMount } from 'svelte';
  import { t } from './i18n.js';
  import { navigate } from './router.js';
  import { connected, feedStatus, mission } from './units.js';
  import Card from './ui/Card.svelte';
  import StatCard from './ui/StatCard.svelte';
  import Badge from './ui/Badge.svelte';
  import EmptyState from './ui/EmptyState.svelte';
  import Skeleton from './ui/Skeleton.svelte';

  let overview = null;
  let career = null;
  let missions = [];
  let debriefs = [];
  let modules = { installed: 0, total: 0 };
  let health = null;
  let trend = [];
  let range = null;
  let syncSettings = null;
  let loading = true;
  let error = '';

  const PLACEHOLDER_MISSIONS = new Set([
    '',
    'tempMission',
    'Unknown mission',
    'Session without mission',
  ]);

  async function getJSON(path) {
    const response = await fetch(path);
    if (!response.ok) throw new Error(`${response.status}`);
    return response.json();
  }

  async function optional(path) {
    try {
      return await getJSON(path);
    } catch {
      return null;
    }
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const [ov, ca, mi, de, mo, he, tr, ra, sy] = await Promise.all([
        getJSON('/api/stats/overview'),
        getJSON('/api/career'),
        getJSON('/api/history/missions?limit=50'),
        getJSON('/api/debriefs'),
        getJSON('/api/modules'),
        getJSON('/api/health'),
        optional('/api/stats/trend?limit=14'),
        optional('/api/range/overview?days=30'),
        optional('/api/sync/settings'),
      ]);
      overview = ov?.enabled === false ? null : ov;
      career = ca;
      missions = (mi.missions ?? []).filter((mission) =>
        (mission.source ?? 'live') !== 'test' && !PLACEHOLDER_MISSIONS.has((mission.name ?? '').trim()));
      debriefs = (de.debriefs ?? []).slice().sort((a, b) => (b.createdAt ?? 0) - (a.createdAt ?? 0));
      modules = { installed: mo.installed ?? 0, total: mo.total ?? 0 };
      health = he;
      trend = tr?.missions ?? [];
      range = ra?.enabled === false ? null : ra?.overview ?? null;
      syncSettings = sy;
    } catch (err) {
      error = err.message;
    } finally {
      loading = false;
    }
  }

  onMount(load);

  $: player = (() => {
    const players = career?.players ?? [];
    return players.find((p) => p.name === career?.currentPlayer) ?? players[0] ?? null;
  })();
  $: hours = player?.totalFlightHours ?? 0;
  $: kills = overview?.kills ?? 0;
  $: deaths = overview?.deaths ?? 0;
  $: kd = deaths > 0 ? (kills / deaths).toFixed(2) : kills > 0 ? '∞' : '—';
  $: latestMission = missions[0] ?? null;
  $: latestDebrief = latestMission
    ? debriefs.find((item) => item.missionId === latestMission.id) ?? null
    : debriefs[0] ?? null;
  $: latest = latestMission ?? latestDebrief;
  $: latestTheatre = latestMission?.theatre || latestDebrief?.theatre || '';
  $: latestDate = latestMission?.startedAt || latestDebrief?.createdAt || 0;
  $: topAircraft = (player?.aircraft ?? []).filter((a) => a.flightHours > 0).slice(0, 5);
  $: maxAircraftHours = Math.max(1, ...topAircraft.map((a) => a.flightHours));
  $: recentMissions = missions.slice(0, 5);
  $: trendMax = Math.max(1, ...trend.map((p) => (p.kills ?? 0) + (p.landings ?? 0)));
  $: activityTotal = trend.reduce((sum, p) => sum + (p.kills ?? 0) + (p.landings ?? 0), 0);
  $: activityBest = trend.reduce((best, p) => Math.max(best, (p.kills ?? 0) + (p.landings ?? 0)), 0);

  function durationText(seconds) {
    if (typeof seconds !== 'number' || !Number.isFinite(seconds) || seconds <= 0) return '—';
    const total = Math.round(seconds);
    const h = Math.floor(total / 3600);
    const m = Math.floor((total % 3600) / 60);
    const s = total % 60;
    if (h > 0) return `${h} h ${String(m).padStart(2, '0')} min`;
    return `${m} min ${String(s).padStart(2, '0')} s`;
  }

  function shortDate(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleDateString(undefined, { day: '2-digit', month: 'short' });
  }

  function dateOf(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleString(undefined, {
      day: '2-digit',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  function summary(debrief) {
    return debrief?.parsed?.summary ?? {};
  }

  function feedKey() {
    if ($feedStatus === 'waiting') return 'overview.feedWaiting';
    if ($connected) return 'overview.feedLive';
    return 'overview.feedOffline';
  }
</script>

<div class="overview">
  {#if loading}
    <div class="stats-grid">
      {#each Array(4) as _}<div class="skeleton-card"><Skeleton lines={2} /></div>{/each}
    </div>
    <Card><Skeleton lines={5} /></Card>
  {:else if error}
    <Card><EmptyState title={$t('overview.error', { detail: '' })} message={error} /></Card>
  {:else}
    <section class="stats-grid">
      <StatCard label={$t('overview.hours')} value={hours ? `${Math.round(hours)} h` : '0 h'} hint={$t('overview.hoursHint')} tone="blue" icon="M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zM12 7v5l3 2" />
      <StatCard label={$t('overview.missions')} value={missions.length} hint={$t('overview.missionsHint')} tone="green" icon="M3 12h18M12 3v18" />
      <StatCard label={$t('overview.kills')} value={kills} hint={$t('overview.killsHint')} tone="red" icon="M4 4l16 16M20 4L4 20" />
      <StatCard label={$t('overview.kd')} value={kd} hint={$t('overview.kdHint', { deaths })} tone="amber" icon="M4 20V10M10 20V4M16 20v-7M22 20H2" />
    </section>

    <div class="dashboard">
      <div class="span-2">
        <Card title={$t('overview.lastFlight')}>
          {#if latest}
            <div class="last">
              <div class="last-head">
                <strong>{latestMission?.name || latestDebrief?.mission || $t('debriefs.label', { id: latestDebrief?.id ?? '' })}</strong>
                {#if latestTheatre}<Badge tone="blue">{latestTheatre}</Badge>{/if}
              </div>
              <p class="meta">{dateOf(latestDate)}</p>
              {#if latestDebrief}
                <div class="last-stats">
                  <span><b>{summary(latestDebrief).kills ?? 0}</b>{$t('debriefs.missionKills')}</span>
                  <span><b>{summary(latestDebrief).landings ?? 0}</b>{$t('debriefs.landings')}</span>
                  <span><b>{durationText(latestDebrief.parsed?.missionTime ?? 0)}</b>{$t('debriefs.duration')}</span>
                </div>
              {:else}
                <p class="meta">{$t('flights.noDebrief')}</p>
              {/if}
              <button class="btn" on:click={() => navigate('flights')}>{$t('overview.viewFlights')}</button>
            </div>
          {:else}
            <EmptyState title={$t('overview.noFlight')} message="" icon="M3 12h18M12 3v18" />
          {/if}
        </Card>
      </div>

      <Card title={$t('overview.dcsStatus')}>
        <div class="status-list">
          <div class="status-row">
            <span class="dot" class:on={$connected}></span>
            <span>{$t(feedKey())}</span>
            <Badge tone={$connected ? 'green' : 'neutral'}>{$connected ? 'DCS' : '—'}</Badge>
          </div>
          <p class="meta">
            {$mission ? $t('overview.inMission', { name: $mission.name }) : $t('overview.noMission')}
          </p>
          <p class="meta">{$t('overview.modules', { installed: modules.installed, total: modules.total })}</p>
          <button class="btn ghost" on:click={() => navigate('settings')}>{$t('overview.openSettings')}</button>
        </div>
      </Card>

      <Card title={$t('overview.topAircraft')} subtitle={$t('overview.topAircraftHint')}>
        {#if topAircraft.length}
          <ul class="aircraft-list">
            {#each topAircraft as aircraft (aircraft.type)}
              <li>
                <div class="aircraft-head">
                  <span>{aircraft.type}</span>
                  <b>{aircraft.flightHours.toFixed(1)} h</b>
                </div>
                <div class="bar"><span style={`width:${Math.max(3, (aircraft.flightHours / maxAircraftHours) * 100)}%`}></span></div>
                <small>{aircraft.landings} {$t('debriefs.landings')}</small>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="meta">{$t('overview.noAircraft')}</p>
        {/if}
      </Card>

      <div class="span-2">
        <Card title={$t('overview.activity')} subtitle={$t('overview.activityHint')}>
          {#if trend.length}
            <div class="activity-summary">
              <div><b>{activityTotal}</b><small>{$t('overview.activityActions')}</small></div>
              <div><b>{activityBest}</b><small>{$t('overview.activityBest')}</small></div>
              <div><b>{trend.length}</b><small>{$t('overview.activityMissions')}</small></div>
            </div>
            <div class="activity-chart">
              <div class="activity-bars">
                {#each trend as point}
                  <div class="activity-col" title={`${point.name} — ${point.kills} ${$t('debriefs.kills')}, ${point.landings} ${$t('debriefs.landings')}`}>
                    <span class="activity-value">{point.kills + point.landings}</span>
                    <div class="activity-bar" style={`height:${Math.max(4, ((point.kills + point.landings) / trendMax) * 100)}%`}></div>
                  </div>
                {/each}
              </div>
              <div class="activity-labels">
                {#each trend as point}
                  <span>{shortDate(point.startedAt)}</span>
                {/each}
              </div>
            </div>
          {:else}
            <p class="meta">{$t('overview.noActivity')}</p>
          {/if}
        </Card>
      </div>

      <Card title={$t('overview.recentMissions')}>
        {#if recentMissions.length}
          <ul class="mission-list">
            {#each recentMissions as item (item.id)}
              <li>
                <div>
                  <strong>{item.name}</strong>
                  <small>{item.theatre || '—'} · {shortDate(item.startedAt)}</small>
                </div>
                {#if item.abandoned}<Badge tone="amber">!</Badge>{/if}
              </li>
            {/each}
          </ul>
        {:else}
          <p class="meta">{$t('overview.noMissions')}</p>
        {/if}
      </Card>

      <Card title={$t('overview.rangeSummary')} subtitle={$t('overview.rangeHint')}>
        {#if range && range.passes > 0}
          <div class="range-kpis">
            <div><b>{range.passes}</b><small>{$t('overview.rangePasses')}</small></div>
            <div><b>{Math.round(range.cep50M ?? range.cepM ?? 0)} m</b><small>CEP 50</small></div>
            <div><b>{Math.round(range.gunPct ?? 0)} %</b><small>{$t('overview.rangeGun')}</small></div>
          </div>
          <button class="btn ghost" on:click={() => navigate('range')}>{$t('overview.openRange')}</button>
        {:else}
          <p class="meta">{$t('overview.noRange')}</p>
          <button class="btn ghost" on:click={() => navigate('range')}>{$t('overview.openRange')}</button>
        {/if}
      </Card>

      <Card title={$t('overview.quickActions')}>
        <div class="quick-actions">
          <button class="btn ghost" on:click={() => navigate('range')}>{$t('overview.openRange')}</button>
          <button class="btn ghost" on:click={() => navigate('replay')}>{$t('overview.openReplay')}</button>
          <button class="btn ghost" on:click={() => navigate('stats')}>{$t('overview.openStats')}</button>
          <button class="btn ghost" on:click={() => navigate('flights')}>{$t('overview.viewFlights')}</button>
        </div>
      </Card>

      <Card title={$t('overview.storage')}>
        <div class="status-row">
          {#if syncSettings?.serverUrl && syncSettings?.hasToken}
            <Badge tone="green">{$t('overview.storageSynced')}</Badge>
          {:else}
            <Badge tone="amber">{$t('overview.storageLocal')}</Badge>
          {/if}
          {#if health?.version}<span class="meta">v{health.version}</span>{/if}
        </div>
        {#if syncSettings?.serverUrl && syncSettings?.hasToken}
          <p class="meta storage-hint">
            {$t('overview.storageSyncedHint', { server: syncSettings.serverUrl })}
          </p>
          {#if syncSettings.lastSync}
            <p class="meta storage-hint">
              {$t('sync.lastSync', { date: new Date(syncSettings.lastSync).toLocaleString() })}
            </p>
          {/if}
        {:else}
          <p class="meta storage-hint">{$t('overview.storageHint')}</p>
        {/if}
      </Card>
    </div>
  {/if}
</div>

<style>
  .overview {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
    width: 100%;
    max-width: none;
    margin: 0;
    padding: 1rem;
  }

  .stats-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
    gap: 0.6rem;
  }

  .skeleton-card {
    padding: 0.8rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
  }

  .dashboard {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 0.6rem;
    align-items: stretch;
  }

  .dashboard > .span-2 {
    grid-column: span 2;
    min-width: 0;
  }

  .dashboard > :global(.card),
  .dashboard > .span-2 > :global(.card) {
    height: 100%;
  }

  .aircraft-list,
  .mission-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.45rem;
  }

  .aircraft-list li {
    display: flex;
    flex-direction: column;
    gap: 0.18rem;
  }

  .aircraft-head {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    font-size: 0.76rem;
  }

  .aircraft-head span {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .aircraft-head b {
    font-variant-numeric: tabular-nums;
    font-weight: 600;
  }

  .aircraft-list .bar {
    height: 6px;
    background: var(--bg-elevated);
    border-radius: 999px;
    overflow: hidden;
  }

  .aircraft-list .bar span {
    display: block;
    height: 100%;
    background: var(--blue);
    border-radius: 999px;
  }

  .aircraft-list small {
    color: var(--muted);
    font-size: 0.66rem;
  }

  .activity-summary {
    display: flex;
    gap: 1.4rem;
    padding-bottom: 0.5rem;
    margin-bottom: 0.55rem;
    border-bottom: 1px solid var(--border);
  }

  .activity-summary div {
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
  }

  .activity-summary b {
    font-size: 1.15rem;
    font-variant-numeric: tabular-nums;
    line-height: 1.1;
  }

  .activity-summary small {
    font-size: 0.66rem;
    color: var(--muted);
  }

  .activity-chart {
    position: relative;
  }

  .activity-bars {
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: clamp(6px, 0.8vw, 16px);
    height: 150px;
    padding: 0 0.5rem;
    border-bottom: 1px solid var(--border);
    background-image: linear-gradient(to top, var(--border) 1px, transparent 1px);
    background-size: 100% 25%;
  }

  .activity-col {
    flex: 1 1 0;
    min-width: 18px;
    max-width: 86px;
    height: 100%;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    align-items: center;
    gap: 0.15rem;
  }

  .activity-value {
    color: var(--muted);
    font-size: 0.62rem;
    font-variant-numeric: tabular-nums;
    line-height: 1;
  }

  .activity-bar {
    width: 70%;
    max-width: 48px;
    min-height: 3px;
    border-radius: 4px 4px 0 0;
    background: linear-gradient(180deg, var(--blue), var(--blue-soft));
    box-shadow: 0 0 12px color-mix(in srgb, var(--blue) 20%, transparent);
    transition: height 0.25s ease, filter 0.15s ease;
  }

  .activity-col:hover .activity-bar {
    filter: brightness(1.18);
  }

  .activity-labels {
    display: flex;
    justify-content: space-between;
    gap: clamp(6px, 0.8vw, 16px);
    padding: 0.3rem 0.5rem 0;
  }

  .activity-labels span {
    flex: 1 1 0;
    max-width: 86px;
    min-width: 18px;
    text-align: center;
    font-size: 0.58rem;
    color: var(--muted);
    white-space: nowrap;
  }

  .mission-list li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding-bottom: 0.4rem;
    border-bottom: 1px solid var(--border);
  }

  .mission-list li:last-child {
    border-bottom: 0;
    padding-bottom: 0;
  }

  .mission-list div {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 0.08rem;
  }

  .mission-list strong {
    font-size: 0.78rem;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .mission-list small {
    color: var(--muted);
    font-size: 0.68rem;
  }

  .range-kpis {
    display: flex;
    gap: 1.1rem;
    margin: 0.1rem 0 0.7rem;
  }

  .range-kpis div {
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
  }

  .range-kpis b {
    font-size: 1.2rem;
    font-variant-numeric: tabular-nums;
  }

  .range-kpis small {
    color: var(--muted);
    font-size: 0.68rem;
  }

  .quick-actions {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.4rem;
  }

  @media (max-width: 1100px) {
    .dashboard {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  .last {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    align-items: flex-start;
  }

  .last-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.45rem;
  }

  .last-head strong {
    font-size: 0.92rem;
  }

  .meta {
    margin: 0;
    color: var(--muted);
    font-size: 0.76rem;
    line-height: 1.45;
  }

  .last-stats {
    display: flex;
    flex-wrap: wrap;
    gap: 0.9rem;
    color: var(--muted);
    font-size: 0.72rem;
  }

  .last-stats span {
    display: flex;
    flex-direction: column;
    gap: 0.05rem;
  }

  .last-stats b {
    color: var(--text);
    font-size: 0.95rem;
    font-variant-numeric: tabular-nums;
  }

  .status-list {
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
    align-items: flex-start;
  }

  .status-row {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    font-size: 0.8rem;
    width: 100%;
  }

  .status-row > :global(.badge) {
    margin-left: auto;
  }

  .dot {
    width: 8px;
    height: 8px;
    border-radius: 50%;
    background: var(--red);
    flex: none;
  }

  .dot.on {
    background: var(--green);
    box-shadow: 0 0 0 3px var(--green-soft);
  }

  .storage-hint {
    margin-top: 0.5rem;
  }

  @media (max-width: 700px) {
    .overview {
      padding: 0.7rem;
    }
    .dashboard {
      grid-template-columns: 1fr;
    }
    .dashboard > .span-2 {
      grid-column: span 1;
    }
  }
</style>
