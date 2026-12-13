<script>
  import { onMount } from 'svelte';
  import { t } from './i18n.js';
  import { sessionUser, isServer } from './session.js';
  import DebriefDetail from './DebriefDetail.svelte';
  import Badge from './ui/Badge.svelte';
  import EmptyState from './ui/EmptyState.svelte';
  import Skeleton from './ui/Skeleton.svelte';
  import { fmtTime } from './debriefs.js';
  import { replayMission } from './replay.js';
  import { navigate } from './router.js';
  import { persisted } from './prefs.js';

  let missions = [];
  let debriefs = [];
  let plans = [];
  let loading = true;
  let error = '';
  const query = persisted('flights.query', '');
  const debriefFilter = persisted('flights.debrief', 'all');
  const sourceFilter = persisted('flights.source', 'all');
  const uploaderFilter = persisted('flights.uploader', '');
  const pilotFilter = persisted('flights.pilot', '');
  const mineOnly = persisted('flights.mineOnly', false);
  const sort = persisted('flights.sort', 'recent');
  let selectedKey = '';
  let pilots = [];
  let accuracy = null;
  let accuracyMission = 0;

  async function loadAccuracy(id) {
    accuracy = null;
    if (!id) return;
    try {
      const body = await getJSON(`/api/range/mission/${id}`);
      accuracy = body?.overview?.passes ? body : null;
    } catch {
      accuracy = null;
    }
  }

  async function getJSON(path) {
    const response = await fetch(path);
    if (!response.ok) throw new Error(`${response.status}`);
    return response.json();
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const missionPath = $pilotFilter
        ? `/api/history/missions?limit=500&pilot=${encodeURIComponent($pilotFilter)}`
        : '/api/history/missions?limit=500';
      const [missionBody, debriefBody, pilotBody, planBody] = await Promise.all([
        getJSON(missionPath),
        getJSON('/api/debriefs?limit=200'),
        getJSON('/api/stats/pilots').catch(() => ({ pilots: [] })),
        getJSON('/api/missions/plans').catch(() => ({ plans: [] })),
      ]);
      missions = missionBody.missions ?? [];
      debriefs = debriefBody.debriefs ?? [];
      plans = planBody.plans ?? [];
      pilots = [...new Set((pilotBody.pilots ?? []).map((pilot) => pilot.name).filter(Boolean))].sort();
    } catch (err) {
      error = err.message;
    } finally {
      loading = false;
    }
  }

  onMount(load);

  function buildFlights(missionList, debriefList, includeOrphans = true) {
    const byMission = new Map();
    for (const debrief of debriefList) {
      if (!debrief.missionId) continue;
      const current = byMission.get(debrief.missionId);
      if (!current || (debrief.createdAt ?? 0) > (current.createdAt ?? 0)) {
        byMission.set(debrief.missionId, debrief);
      }
    }

    const flights = missionList.map((mission) => {
      const debrief = byMission.get(mission.id) ?? null;
      return {
        key: `m${mission.id}`,
        mission,
        debrief,
        at: flightTimes({ mission, debrief }).end || mission.endedAt || mission.startedAt || 0,
      };
    });

    if (includeOrphans) {
      const known = new Set(missionList.map((mission) => mission.id));
      for (const debrief of debriefList) {
        if (debrief.missionId && known.has(debrief.missionId)) continue;
        flights.push({
          key: `d${debrief.id}`,
          mission: null,
          debrief,
          at: debrief.createdAt ?? 0,
        });
      }
    }

    return flights.sort((a, b) => b.at - a.at);
  }

  $: allFlights = buildFlights(missions, debriefs, !$pilotFilter);
  $: uploaders = [...new Set(missions.map((mission) => mission.uploader).filter(Boolean))].sort();
  // A pilot persisted from a previous session may have left the server roster.
  $: if ($pilotFilter && pilots.length > 0 && !pilots.includes($pilotFilter)) {
    $pilotFilter = '';
    load();
  }
  $: flights = allFlights.filter((flight) => {
    const name = `${flight.mission?.name ?? ''} ${flight.debrief?.mission ?? ''} ${flight.mission?.theatre ?? flight.debrief?.theatre ?? ''}`.toLowerCase();
    if ($query && !name.includes($query.trim().toLowerCase())) return false;
    if ($debriefFilter === 'with' && !flight.debrief) return false;
    if ($debriefFilter === 'without' && flight.debrief) return false;
    if ($sourceFilter !== 'all' && (flight.mission?.source ?? 'live') !== $sourceFilter) return false;
    if ($uploaderFilter && flight.mission?.uploader !== $uploaderFilter) return false;
    if ($mineOnly && $isServer && flight.mission?.ownerId !== $sessionUser?.id) return false;
    return true;
  }).sort((a, b) => {
    if ($sort === 'oldest') return flightTime(a) - flightTime(b);
    if ($sort === 'name') return title(a).localeCompare(title(b));
    if ($sort === 'duration') return flightDuration(b) - flightDuration(a);
    return flightTime(b) - flightTime(a);
  });

  $: if (flights.length > 0 && !flights.some((flight) => flight.key === selectedKey)) {
    selectedKey = flights[0].key;
  }
  $: selected = flights.find((flight) => flight.key === selectedKey) ?? null;
  $: selectedTimes = selected ? flightTimes(selected) : null;
  $: missionId = selected?.mission?.id ?? 0;
  $: if (missionId !== accuracyMission) {
    accuracyMission = missionId;
    loadAccuracy(missionId);
  }

  function dateOf(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleString(undefined, {
      year: 'numeric',
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  // A live session can be closed long before the debrief arrives, or the other
  // way around. When both exist, prefer the live span if it matches the debrief
  // duration; otherwise rebuild the span from the debrief's mission time.
  function flightTimes(flight) {
    const mission = flight?.mission;
    const debrief = flight?.debrief;
    const missionTime = Number(debrief?.parsed?.missionTime) || 0;
    const started = mission?.startedAt || 0;
    const ended = mission?.endedAt || mission?.lastActivityAt || 0;
    const liveMs = started && ended ? Math.max(0, ended - started) : 0;

    if (missionTime > 0) {
      const debriefMs = missionTime * 1000;
      if (liveMs > 0 && Math.abs(liveMs - debriefMs) <= Math.max(60000, debriefMs * 0.02)) {
        return { start: started, end: ended, durationMs: liveMs, fromDebrief: false };
      }
      const end = debrief?.createdAt || ended || started;
      return { start: end - debriefMs, end, durationMs: debriefMs, fromDebrief: true };
    }

    const end = ended || debrief?.createdAt || started;
    return {
      start: started,
      end,
      durationMs: started && end ? Math.max(0, end - started) : 0,
      fromDebrief: false,
    };
  }

  function durationText(ms) {
    if (!ms || ms < 0) return '—';
    const total = Math.round(ms / 1000);
    if (total < 60) return `${total} s`;
    if (total >= 3600) {
      const hours = Math.floor(total / 3600);
      const minutes = Math.floor((total % 3600) / 60);
      return `${hours} h ${String(minutes).padStart(2, '0')}`;
    }
    return `${Math.floor(total / 60)} min`;
  }

  function summary(flight) {
    return flight?.debrief?.parsed?.summary ?? {};
  }

  function title(flight) {
    return flight.mission?.name || flight.debrief?.mission || `#${flight.mission?.id ?? flight.debrief?.id}`;
  }

  function flightTime(flight) {
    return flightTimes(flight).end;
  }

  function flightDuration(flight) {
    return flightTimes(flight).durationMs;
  }

  function openReplay(missionId) {
    replayMission.set(missionId);
    navigate('replay');
  }
</script>

<section class="flights">
  <div class="toolbar">
    <input class="search" type="search" bind:value={$query} placeholder={$t('flights.search')} aria-label={$t('flights.search')} />
    <select bind:value={$debriefFilter} aria-label={$t('flights.debrief')}>
      <option value="all">{$t('flights.all')}</option>
      <option value="with">{$t('flights.withDebrief')}</option>
      <option value="without">{$t('flights.withoutDebrief')}</option>
    </select>
    <select bind:value={$sourceFilter} aria-label={$t('flights.source')}>
      <option value="all">{$t('flights.sourceAll')}</option>
      <option value="live">{$t('flights.sourceLive')}</option>
      <option value="test">{$t('flights.sourceTest')}</option>
    </select>
    <select bind:value={$sort} aria-label={$t('flights.sort')}>
      <option value="recent">{$t('flights.sortRecent')}</option>
      <option value="oldest">{$t('flights.sortOldest')}</option>
      <option value="name">{$t('flights.sortName')}</option>
      <option value="duration">{$t('flights.sortDuration')}</option>
    </select>
    {#if pilots.length > 0}
      <select value={$pilotFilter} aria-label={$t('flights.pilot')}
        on:change={(event) => { $pilotFilter = event.currentTarget.value; load(); }}>
        <option value="">{$t('flights.allPilots')}</option>
        {#each pilots as pilot (pilot)}
          <option value={pilot}>{pilot}</option>
        {/each}
      </select>
    {/if}
    {#if $isServer}
      <select bind:value={$uploaderFilter} aria-label={$t('flights.uploader')}>
        <option value="">{$t('flights.allUploaders')}</option>
        {#each uploaders as uploader (uploader)}
          <option value={uploader}>{uploader}</option>
        {/each}
      </select>
      <label class="mine">
        <input type="checkbox" bind:checked={$mineOnly} />
        {$t('flights.mine')}
      </label>
    {/if}
    <span class="count">{$t(flights.length === 1 ? 'flights.countOne' : 'flights.count', { count: flights.length })}</span>
    <button class="btn ghost" on:click={load}>{$t('flights.refresh')}</button>
  </div>

  {#if !$isServer && plans.length > 0}
    <section class="plans panel">
      <h3>{$t('flights.plans')}</h3>
      <ul>
        {#each plans as plan (plan.uid || plan.id)}
          <li>
            <strong>{plan.name}</strong>
            <span>{plan.departure || '-'} → {plan.arrival || '-'}</span>
            <span>{plan.aircraft || '-'}</span>
            <span>{plan.route?.length ?? 0} {$t('flights.waypoints')}</span>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if loading}
    <div class="panel"><Skeleton lines={8} /></div>
  {:else if error}
    <EmptyState title={$t('flights.error', { detail: '' })} message={error} />
  {:else if flights.length === 0}
    <EmptyState title={$t('flights.none')} message="" icon="M3 12h18M12 3v18" />
  {:else}
    <div class="split">
      <ul class="list">
        {#each flights as flight (flight.key)}
          <li>
            <button class:selected={flight.key === selectedKey} on:click={() => (selectedKey = flight.key)}>
              <span class="row-head">
                <span class="name">{title(flight)}</span>
                {#if flight.mission?.source === 'test'}<Badge tone="amber">{$t('flights.sourceTest')}</Badge>{/if}
                {#if flight.mission?.abandoned && !flight.debrief}<Badge tone="amber">{$t('flights.abandoned')}</Badge>{/if}
                {#if flight.debrief}<Badge tone="blue">{$t('flights.debrief')}</Badge>{/if}
              </span>
              <span class="sub">
                {dateOf(flight.at)}
                {#if flight.mission?.theatre ?? flight.debrief?.theatre}· {flight.mission?.theatre ?? flight.debrief?.theatre}{/if}
                {#if flight.mission?.uploader}· {flight.mission.uploader}{/if}
              </span>
              <span class="sub">
                {durationText(flightDuration(flight))}
                {#if flight.debrief}· {summary(flight).kills ?? 0} {$t('debriefs.missionKills')} · {fmtTime(flight.debrief.parsed?.missionTime ?? 0)}{/if}
              </span>
            </button>
          </li>
        {/each}
      </ul>

      <div class="detail panel">
        {#if selected}
          <header class="detail-head">
            <div>
              <h2>{title(selected)}</h2>
              <p class="meta">
                {dateOf(selected.at)}
                {#if selected.mission?.theatre ?? selected.debrief?.theatre}· {selected.mission?.theatre ?? selected.debrief?.theatre}{/if}
                {#if selected.mission?.uploader}· {$t('flights.uploader')}: {selected.mission.uploader}{/if}
              </p>
            </div>
            {#if selected.mission && !$isServer}
              <button class="btn ghost replay-btn" on:click={() => openReplay(selected.mission.id)}>
                <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5l11 7-11 7z" /></svg>
                {$t('flights.replay')}
              </button>
            {/if}
          </header>

          {#if selectedTimes}
            <div class="meta-grid">
              <div><span>{$t('flights.started')}</span>{dateOf(selectedTimes.start)}</div>
              <div><span>{$t('flights.ended')}</span>{selectedTimes.end ? dateOf(selectedTimes.end) : $t('flights.inProgress')}</div>
              <div><span>{$t('flights.duration')}</span>{durationText(selectedTimes.durationMs)}</div>
              {#if selected.mission}
                <div><span>{$t('flights.winner')}</span>{selected.mission.winner || '—'}</div>
              {/if}
              {#if selected.mission?.abandoned}
                <div><span>{$t('flights.status')}</span>{selected.debrief ? $t('flights.recovered') : $t('flights.abandoned')}</div>
              {/if}
            </div>
          {/if}

          {#if accuracy?.overview?.passes}
            <div class="meta-grid accuracy">
              <div><span>{$t('flights.rangePasses')}</span>{accuracy.overview.passes}</div>
              <div><span>{$t('flights.cep50')}</span>{accuracy.overview.cep50M.toFixed(0)} m</div>
              <div><span>{$t('flights.cep90')}</span>{accuracy.overview.cep90M.toFixed(0)} m</div>
              <div><span>{$t('flights.meanMiss')}</span>{accuracy.overview.meanDistanceM.toFixed(0)} m</div>
              {#if accuracy.overview.gunPasses > 0}
                <div><span>{$t('flights.gunAccuracy')}</span>{accuracy.overview.gunPct.toFixed(0)} %</div>
              {/if}
            </div>
          {/if}

          {#if selected.debrief}
            <DebriefDetail debrief={selected.debrief} />
          {:else}
            <EmptyState title={$t('flights.noDebrief')} message="" icon="M6 2h9l5 5v15H6z" />
          {/if}
        {:else}
          <EmptyState title={$t('flights.select')} message="" />
        {/if}
      </div>
    </div>
  {/if}
</section>

<style>
  .flights {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    height: 100%;
    min-height: 0;
    padding: 1rem;
  }

  .toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.45rem;
    flex: none;
  }

  .search {
    flex: 1;
    min-width: 160px;
    max-width: 320px;
    padding: 0.38rem 0.55rem;
    color: var(--text);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    font-size: 0.8rem;
  }

  .search:focus {
    outline: none;
    border-color: var(--blue);
  }

  select {
    padding: 0.36rem 0.45rem;
    color: var(--text);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    font-size: 0.78rem;
  }

  .count {
    color: var(--muted);
    font-size: 0.76rem;
    font-variant-numeric: tabular-nums;
  }

  .plans {
    flex: none;
    padding: 0.55rem 0.7rem;
  }

  .plans h3 {
    margin: 0 0 0.35rem;
    font-size: 0.7rem;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  .plans ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .plans li {
    display: flex;
    flex-wrap: wrap;
    gap: 0.7rem;
    align-items: baseline;
    font-size: 0.76rem;
    color: var(--muted);
  }

  .plans li strong {
    color: var(--text);
    font-weight: 500;
  }

  .mine {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--muted);
    font-size: 0.76rem;
    white-space: nowrap;
  }

  .mine input {
    accent-color: var(--blue);
  }

  .split {
    display: grid;
    grid-template-columns: minmax(240px, 320px) 1fr;
    gap: 0.6rem;
    flex: 1;
    min-height: 0;
  }

  .list {
    list-style: none;
    margin: 0;
    padding: 0.15rem;
    overflow-y: auto;
    min-height: 0;
  }

  .list li {
    margin-bottom: 0.3rem;
  }

  .list button {
    display: flex;
    flex-direction: column;
    gap: 0.12rem;
    width: 100%;
    padding: 0.5rem 0.6rem;
    text-align: left;
    color: var(--text);
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
    cursor: pointer;
  }

  .list button:hover {
    border-color: var(--border-strong);
  }

  .list button.selected {
    border-color: var(--blue);
    background: color-mix(in srgb, var(--blue) 12%, var(--panel));
  }

  .row-head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.3rem;
    min-width: 0;
  }

  .name {
    font-size: 0.84rem;
    font-weight: 600;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    flex: 1;
  }

  .sub {
    color: var(--muted);
    font-size: 0.72rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .panel {
    min-height: 0;
    padding: 0.8rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
  }

  .detail {
    overflow-y: auto;
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
  }

  .detail-head {
    display: flex;
    justify-content: space-between;
    gap: 0.6rem;
  }

  h2 {
    margin: 0;
    font-size: 1rem;
  }

  .meta {
    margin: 0.15rem 0 0;
    color: var(--muted);
    font-size: 0.75rem;
  }

  .replay-btn {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    align-self: flex-start;
    white-space: nowrap;
  }

  .replay-btn svg {
    width: 0.75rem;
    height: 0.75rem;
    fill: currentColor;
  }

  .meta-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(120px, 1fr));
    gap: 0.4rem;
  }

  .meta-grid div {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    padding: 0.45rem 0.55rem;
    background: var(--bg-elevated);
    border: 1px solid var(--border);
    border-radius: var(--radius-sm);
    font-size: 0.78rem;
  }

  .meta-grid span {
    color: var(--muted);
    font-size: 0.68rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  @media (max-width: 760px) {
    .flights {
      height: auto;
      padding: 0.7rem;
    }

    .split {
      grid-template-columns: 1fr;
      flex: none;
    }

    .list {
      max-height: 42vh;
    }

    .detail {
      overflow: visible;
    }
  }
</style>
