<script>
  /**
   * Mission replay: a read-only 2D timeline of the position samples the tracker
   * already stores. The server decimates long tracks, and the UI can fetch one
   * selected unit again in higher resolution.
   */
  import { onDestroy, onMount, tick } from 'svelte';
  import { t } from './i18n.js';
  import { isServer } from './session.js';
  import EmptyState from './ui/EmptyState.svelte';
  import Skeleton from './ui/Skeleton.svelte';
  import {
    replayMission,
    computeBounds,
    projectPoint,
    interpolateUnit,
    formatClock,
    formatAltitude,
    formatHeading,
    unitLabel,
    coalitionColor,
    normalizeCoalition,
    trackDuration,
  } from './replay.js';

  const SPEEDS = [1, 10, 60, 300];
  let missions = [];
  let missionId = 0;
  let track = null;
  let loading = true;
  let loadingTrack = false;
  let error = '';
  let playing = false;
  let speed = 60;
  let time = 0;
  let visibleIds = [];
  let bounds = null;
  let canvas = null;
  let wrap = null;
  let width = 900;
  let height = 520;
  let raf = 0;
  let lastFrame = 0;
  let drawQueued = false;
  let initialized = false;
  let detailLoading = false;
  let resizeObserver = null;

  async function getJSON(path) {
    const response = await fetch(path, { cache: 'no-store' });
    if (!response.ok) throw new Error(`${response.status}`);
    return response.json();
  }

  onMount(async () => {
    try {
      const body = await getJSON('/api/history/missions?limit=500');
      missions = body.missions ?? [];
      const wanted = Number($replayMission) || 0;
      // Trust the Flights selection even when it is older than the first page of
      // missions; loadTrack adds its metadata to the selector once loaded.
      missionId = wanted || missions[0]?.id || 0;
      if (missionId) await loadTrack(missionId);
    } catch (err) {
      error = String(err.message ?? err);
    } finally {
      loading = false;
      initialized = true;
    }
  });

  onDestroy(() => {
    stop();
    resizeObserver?.disconnect();
  });

  // A palette result or the Flights button can pick a mission while the page is
  // already mounted; keep the selector and the store in step.
  $: if (initialized && $replayMission && $replayMission !== missionId) {
    missionId = $replayMission;
    loadTrack(missionId);
  }

  $: visibleUnits = (track?.units ?? []).filter((unit) => visibleIds.includes(unit.unitId));
  $: if (track) bounds = computeBounds(visibleUnits, track.losses ?? []);
  $: focusPosition = track ? interpolateUnit(visibleUnits[0], time) : null;
  $: redrawKey = `${time}|${visibleIds.join(',')}|${width}x${height}`;
  $: if (canvas && track && redrawKey) requestDraw();

  // The map branch only renders once `loading` is false, so the canvas binding
  // can appear after loadTrack has finished. This reactive block attaches the
  // observer and sizes the bitmap when the element actually exists; without it
  // the canvas keeps its default 300x150 bitmap and the tracks are clipped.
  $: if (canvas && wrap) {
    if (!resizeObserver) {
      resizeObserver = new ResizeObserver(resize);
      resizeObserver.observe(wrap);
    }
    resize();
  }

  async function loadTrack(id, units = '', limit = 8000) {
    if (!id) return;
    stop();
    loadingTrack = true;
    error = '';
    try {
      const query = new URLSearchParams({ limit: String(limit) });
      if (units) query.set('units', units);
      const body = await getJSON(`/api/missions/${id}/track?${query}`);
      track = body.enabled === false ? null : body;
      if (track) {
        if (track.mission && !missions.some((mission) => mission.id === track.mission.id)) {
          missions = [track.mission, ...missions];
        }
        visibleIds = (track.units ?? []).map((unit) => unit.unitId);
        time = track.from ?? 0;
        await tick();
        resize();
      }
    } catch (err) {
      error = String(err.message ?? err);
      track = null;
    } finally {
      loadingTrack = false;
    }
  }

  function selectMission() {
    replayMission.set(missionId);
    loadTrack(missionId);
  }

  function resize() {
    if (!wrap || !canvas) return;
    const rect = wrap.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    width = Math.max(320, Math.floor(rect.width));
    height = Math.max(280, Math.floor(rect.height));
    canvas.width = Math.floor(width * dpr);
    canvas.height = Math.floor(height * dpr);
    canvas.style.width = `${width}px`;
    canvas.style.height = `${height}px`;
    const ctx = canvas.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    requestDraw();
  }

  function requestDraw() {
    if (drawQueued) return;
    drawQueued = true;
    requestAnimationFrame(() => {
      drawQueued = false;
      draw();
    });
  }

  function draw() {
    if (!canvas || !track) return;
    const ctx = canvas.getContext('2d');
    ctx.clearRect(0, 0, width, height);
    ctx.fillStyle = 'rgba(9, 13, 19, 0.72)';
    ctx.fillRect(0, 0, width, height);

    // A light graticule gives the eye a sense of scale without claiming to be
    // a real map: the replay is an analytic view, not a navigation chart.
    ctx.strokeStyle = 'rgba(255, 255, 255, 0.045)';
    ctx.lineWidth = 1;
    for (let i = 1; i < 8; i++) {
      const x = (width * i) / 8;
      const y = (height * i) / 8;
      ctx.beginPath();
      ctx.moveTo(x, 0);
      ctx.lineTo(x, height);
      ctx.moveTo(0, y);
      ctx.lineTo(width, y);
      ctx.stroke();
    }

    const box = bounds ?? computeBounds(visibleUnits, track.losses ?? []);
    for (const unit of visibleUnits) {
      const points = unit.points ?? [];
      if (points.length === 0) continue;
      ctx.beginPath();
      for (let i = 0; i < points.length; i++) {
        const point = projectPoint(points[i].lat, points[i].lng, box, width, height);
        if (i === 0) ctx.moveTo(point.x, point.y);
        else ctx.lineTo(point.x, point.y);
      }
      ctx.strokeStyle = coalitionColor(unit.coalition);
      ctx.globalAlpha = unit.ownship ? 0.9 : 0.58;
      ctx.lineWidth = unit.ownship ? 2.4 : 1.35;
      ctx.stroke();
    }
    ctx.globalAlpha = 1;

    for (const loss of track.losses ?? []) {
      const point = projectPoint(loss.lat, loss.lng, box, width, height);
      ctx.strokeStyle = coalitionColor(loss.coalition);
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.moveTo(point.x - 5, point.y - 5);
      ctx.lineTo(point.x + 5, point.y + 5);
      ctx.moveTo(point.x + 5, point.y - 5);
      ctx.lineTo(point.x - 5, point.y + 5);
      ctx.stroke();
    }

    for (const unit of visibleUnits) {
      const position = interpolateUnit(unit, time);
      if (!position) continue;
      const point = projectPoint(position.lat, position.lng, box, width, height);
      const color = coalitionColor(unit.coalition);
      if (unit.ownship) {
        const radians = ((position.heading ?? 0) - 90) * (Math.PI / 180);
        ctx.strokeStyle = color;
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(point.x, point.y);
        ctx.lineTo(point.x + Math.cos(radians) * 15, point.y + Math.sin(radians) * 15);
        ctx.stroke();
      }
      ctx.beginPath();
      ctx.arc(point.x, point.y, unit.ownship ? 5 : 3.4, 0, Math.PI * 2);
      ctx.fillStyle = color;
      ctx.fill();
      ctx.strokeStyle = '#0d1117';
      ctx.lineWidth = 1.4;
      ctx.stroke();
    }
  }

  function toggleUnit(unitId) {
    visibleIds = visibleIds.includes(unitId)
      ? visibleIds.filter((id) => id !== unitId)
      : [...visibleIds, unitId];
  }

  function showAll() {
    visibleIds = (track?.units ?? []).map((unit) => unit.unitId);
  }

  function seek(event) {
    if (!track) return;
    stop();
    time = Number(event.currentTarget.value);
  }

  function togglePlay() {
    if (!track || trackDuration(track) <= 0) return;
    if (playing) {
      stop();
      return;
    }
    if (time >= track.to) time = track.from;
    playing = true;
    lastFrame = performance.now();
    raf = requestAnimationFrame(stepFrame);
  }

  function stepFrame(now) {
    if (!playing || !track) return;
    // Clamp the frame delta: a background tab must not teleport the playhead.
    const delta = Math.min(250, now - lastFrame);
    lastFrame = now;
    time += delta * speed;
    if (time >= track.to) {
      time = track.to;
      playing = false;
    }
    requestDraw();
    raf = playing ? requestAnimationFrame(stepFrame) : 0;
  }

  function stop() {
    playing = false;
    if (raf) cancelAnimationFrame(raf);
    raf = 0;
  }

  async function loadDetail() {
    if (!track || visibleIds.length !== 1 || detailLoading) return;
    const unitId = visibleIds[0];
    detailLoading = true;
    try {
      const body = await getJSON(
        `/api/missions/${missionId}/track?units=${encodeURIComponent(unitId)}&limit=12000`
      );
      const detail = (body.units ?? [])[0];
      if (detail) {
        track = {
          ...track,
          units: track.units.map((unit) =>
            unit.unitId === unitId ? { ...unit, points: detail.points ?? [] } : unit
          ),
        };
      }
    } catch (err) {
      error = String(err.message ?? err);
    } finally {
      detailLoading = false;
    }
  }

  function dateOf(ms) {
    if (!ms) return '—';
    return new Date(ms).toLocaleString(undefined, {
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    });
  }

  function coalitionLabel(coalition) {
    const key = `replay.coalition.${normalizeCoalition(coalition)}`;
    return $t(key);
  }
</script>

<section class="replay">
  <div class="toolbar">
    <label class="mission-select">
      <span>{$t('replay.mission')}</span>
      <select bind:value={missionId} on:change={selectMission} disabled={missions.length === 0}>
        {#each missions as mission (mission.id)}
          <option value={mission.id}>{mission.name} · {dateOf(mission.startedAt)}</option>
        {/each}
      </select>
    </label>
    {#if track}
      <span class="muted">{$t('replay.from')} {dateOf(track.from)}</span>
    {/if}
    <span class="spacer"></span>
    {#if loadingTrack}<span class="muted">{$t('replay.loading')}</span>{/if}
  </div>

  {#if loading}
    <div class="panel"><Skeleton lines={8} /></div>
  {:else if error}
    <EmptyState title={$t('replay.error', { detail: '' })} message={error} />
  {:else if missions.length === 0}
    <EmptyState title={$t('replay.noMissions')} message={$t('replay.noMissionsHint')} icon="M3 12h18M12 3v18" />
  {:else if !track || ((track.units?.length ?? 0) === 0 && (track.losses?.length ?? 0) === 0)}
    <EmptyState title={$t('replay.noTrack')} message={$t('replay.noTrackHint', { hours: track?.retentionHours ?? 24 })} />
  {:else}
    <div class="layout">
      <div class="map-wrap" bind:this={wrap}>
        <canvas bind:this={canvas} aria-label={$t('replay.mapLabel')}></canvas>
        <div class="hud top">
          <strong>{track.mission?.name}</strong>
          <span>{$t('replay.time')} {formatClock(time - track.from)} / {formatClock(trackDuration(track))}</span>
        </div>
        {#if focusPosition}
          <div class="hud bottom">
            <span>{formatAltitude(focusPosition.alt)}</span>
            <span>{formatHeading(focusPosition.heading)}</span>
            <span class="muted">{visibleIds.length} / {track.units.length}</span>
          </div>
        {/if}
      </div>

      <aside class="side">
        <div class="playback">
          <button class="play" class:active={playing} on:click={togglePlay} disabled={trackDuration(track) <= 0}
            title={playing ? $t('replay.pause') : $t('replay.play')} aria-label={playing ? $t('replay.pause') : $t('replay.play')}>
            {#if playing}
              <svg viewBox="0 0 24 24" aria-hidden="true"><rect x="6" y="5" width="4" height="14" /><rect x="14" y="5" width="4" height="14" /></svg>
            {:else}
              <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M8 5l11 7-11 7z" /></svg>
            {/if}
          </button>
          <input class="timeline" type="range" min={track.from} max={track.to} step="1000" value={time}
            on:input={seek} aria-label={$t('replay.time')} />
          <div class="speeds">
            {#each SPEEDS as value (value)}
              <button class:active={speed === value} on:click={() => (speed = value)}>×{value}</button>
            {/each}
          </div>
        </div>

        <div class="legend">
          <header>
            <span>{$t('replay.units')}</span>
            <button class="link" on:click={showAll}>{$t('replay.all')}</button>
          </header>
          <ul>
            {#each track.units as unit (unit.unitId)}
              <li class:off={!visibleIds.includes(unit.unitId)}>
                <label>
                  <input type="checkbox" checked={visibleIds.includes(unit.unitId)}
                    on:change={() => toggleUnit(unit.unitId)} />
                  <span class="dot" style="background:{coalitionColor(unit.coalition)}"></span>
                  <span class="unit-name">{unitLabel(unit)}</span>
                  <span class="unit-meta">{unit.type}</span>
                  {#if unit.ownship}<span class="badge">{$t('replay.ownship')}</span>{/if}
                </label>
              </li>
            {/each}
          </ul>
          {#if track.losses?.length}
            <p class="losses">
              <span class="cross">×</span>
              {$t('replay.lossCount', { count: track.losses.length })}
            </p>
          {/if}
          <div class="coalitions">
            <span><i style="background:{coalitionColor('blue')}"></i>{coalitionLabel('blue')}</span>
            <span><i style="background:{coalitionColor('red')}"></i>{coalitionLabel('red')}</span>
            <span><i style="background:{coalitionColor('neutral')}"></i>{coalitionLabel('neutral')}</span>
          </div>
        </div>

        {#if visibleIds.length === 1}
          <button class="btn ghost" on:click={loadDetail} disabled={detailLoading}>
            {detailLoading ? $t('replay.loading') : $t('replay.detail')}
          </button>
        {/if}
        {#if track.truncated}<p class="note">{$t('replay.truncated')}</p>{/if}
        {#if $isServer}<p class="note">{$t('replay.serverHint')}</p>{/if}
      </aside>
    </div>
  {/if}
</section>

<style>
  .replay {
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
    gap: 0.55rem;
    flex: none;
  }

  .mission-select {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    color: var(--muted);
    font-size: 0.76rem;
  }

  select {
    max-width: min(420px, 60vw);
    padding: 0.36rem 0.45rem;
    color: var(--text);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    font-size: 0.78rem;
  }

  .spacer {
    flex: 1;
  }

  .muted {
    color: var(--muted);
    font-size: 0.76rem;
  }

  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 280px;
    gap: 0.7rem;
    flex: 1;
    min-height: 0;
  }

  .map-wrap {
    position: relative;
    min-height: 320px;
    overflow: hidden;
    background: #090d13;
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }

  canvas {
    display: block;
    width: 100%;
    height: 100%;
  }

  .hud {
    position: absolute;
    display: flex;
    gap: 0.7rem;
    align-items: baseline;
    padding: 0.4rem 0.6rem;
    color: var(--text);
    background: rgba(9, 13, 19, 0.72);
    border: 1px solid rgba(255, 255, 255, 0.08);
    border-radius: var(--radius-sm);
    font-size: 0.74rem;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }

  .hud.top {
    top: 0.6rem;
    left: 0.6rem;
  }

  .hud.bottom {
    right: 0.6rem;
    bottom: 0.6rem;
  }

  .side {
    display: flex;
    flex-direction: column;
    gap: 0.55rem;
    min-height: 0;
    overflow: auto;
  }

  .playback {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.45rem;
    padding: 0.55rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }

  .play {
    display: grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    padding: 0;
    color: var(--text);
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 50%;
    cursor: pointer;
  }

  .play.active {
    color: var(--blue);
    border-color: var(--blue);
  }

  .play svg {
    width: 0.9rem;
    height: 0.9rem;
    fill: currentColor;
  }

  .timeline {
    flex: 1;
    min-width: 100px;
    accent-color: var(--blue);
  }

  .speeds {
    display: flex;
    gap: 0.2rem;
  }

  .speeds button {
    padding: 0.18rem 0.32rem;
    color: var(--muted);
    background: transparent;
    border: 1px solid transparent;
    border-radius: 4px;
    font-size: 0.68rem;
    font-variant-numeric: tabular-nums;
    cursor: pointer;
  }

  .speeds button.active {
    color: var(--text);
    background: var(--bg-elevated);
    border-color: var(--border-strong);
  }

  .legend {
    padding: 0.55rem;
    background: var(--panel);
    border: 1px solid var(--border);
    border-radius: var(--radius);
  }

  .legend header {
    display: flex;
    justify-content: space-between;
    align-items: baseline;
    margin-bottom: 0.4rem;
    color: var(--muted);
    font-size: 0.7rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
  }

  .legend ul {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    max-height: 300px;
    margin: 0;
    padding: 0;
    overflow: auto;
    list-style: none;
  }

  .legend label {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    padding: 0.18rem 0.25rem;
    border-radius: 4px;
    font-size: 0.75rem;
    cursor: pointer;
  }

  .legend label:hover {
    background: var(--bg-elevated);
  }

  .legend li.off {
    opacity: 0.42;
  }

  .legend .dot {
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    flex: none;
  }

  .unit-name {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .unit-meta {
    margin-left: auto;
    color: var(--muted);
    font-size: 0.66rem;
    white-space: nowrap;
  }

  .badge {
    padding: 0 0.25rem;
    color: var(--blue);
    border: 1px solid color-mix(in srgb, var(--blue) 45%, transparent);
    border-radius: 4px;
    font-size: 0.6rem;
    text-transform: uppercase;
  }

  .losses {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    margin: 0.45rem 0 0;
    color: var(--muted);
    font-size: 0.72rem;
  }

  .cross {
    color: var(--red);
    font-weight: 700;
  }

  .coalitions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.55rem;
    margin-top: 0.45rem;
    color: var(--muted);
    font-size: 0.68rem;
  }

  .coalitions span {
    display: flex;
    align-items: center;
    gap: 0.25rem;
  }

  .coalitions i {
    width: 0.5rem;
    height: 0.5rem;
    border-radius: 50%;
  }

  .link {
    padding: 0;
    color: var(--blue);
    background: none;
    border: 0;
    font-size: 0.68rem;
    cursor: pointer;
  }

  .note {
    margin: 0;
    color: var(--muted);
    font-size: 0.7rem;
    line-height: 1.4;
  }

  @media (max-width: 900px) {
    .layout {
      grid-template-columns: minmax(0, 1fr);
      grid-template-rows: minmax(320px, 1fr) auto;
    }

    .side {
      max-height: 42vh;
    }
  }
</style>
