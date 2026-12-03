<script>
  /**
   * Ctrl/Cmd+K palette: navigate the application, jump to a recent mission's
   * replay, or open the checklist library. Results are ranked by a small fuzzy
   * score; keyboard navigation is first-class.
   */
  import { tick } from 'svelte';
  import { t } from './i18n.js';
  import { isServer, isAdmin } from './session.js';
  import { NAV_GROUPS, SERVER_NAV_GROUPS, navigate } from './router.js';
  import { replayMission } from './replay.js';
  import { checklists, loadChecklists } from './checklists.js';
  import { paletteOpen, closePalette, scoreMatch } from './commandPalette.js';

  let query = '';
  let index = 0;
  let input = null;
  let missions = [];
  let missionsAt = 0;
  let loadingMissions = false;

  $: pageCommands = (($isServer ? SERVER_NAV_GROUPS : NAV_GROUPS) ?? [])
    .flatMap((group) =>
      group.items
        .filter((item) => item.id !== 'admin' || $isAdmin)
        .map((item) => ({
          kind: 'page',
          id: item.id,
          label: $t(item.label),
          subtitle: $t(item.subtitle),
          run: () => navigate(item.id),
        }))
    );

  // Checklists remain a server-only page; the desktop navigation no longer
  // exposes it.
  $: checklistCommands = !$isServer
    ? []
    : ($checklists ?? []).slice(0, 100).map((checklist) => ({
        kind: 'checklist',
        id: checklist.uid,
        label: checklist.name,
        subtitle: [$t(`phase.${checklist.phase}`), checklist.aircraft].filter(Boolean).join(' · '),
        run: () => navigate('checklists'),
      }));

  // Replay is desktop-only: a server has missions but no telemetry to draw.
  $: missionCommands = $isServer
    ? []
    : missions.slice(0, 100).map((mission) => ({
        kind: 'mission',
        id: `m${mission.id}`,
        label: mission.name,
        subtitle: [mission.theatre, dateOf(mission.startedAt)].filter(Boolean).join(' · '),
        run: () => {
          replayMission.set(mission.id);
          navigate('replay');
        },
      }));

  $: all = [...pageCommands, ...missionCommands, ...checklistCommands];
  $: results = rank(all, query);
  $: if (results.length > 0 && index >= results.length) index = 0;

  async function prepare() {
    query = '';
    index = 0;
    if (!$isServer && Date.now() - missionsAt > 60_000 && !loadingMissions) {
      loadingMissions = true;
      try {
        const response = await fetch('/api/history/missions?limit=200', { cache: 'no-store' });
        if (response.ok) {
          const body = await response.json();
          missions = body.missions ?? [];
          missionsAt = Date.now();
        }
      } catch {
        /* the palette still offers pages and checklists */
      } finally {
        loadingMissions = false;
      }
    }
    if ($isServer && ($checklists ?? []).length === 0) loadChecklists();
    await tick();
    input?.focus();
    input?.select();
  }

  $: if ($paletteOpen) prepare();

  function rank(items, text) {
    const needle = text.trim();
    if (!needle) return items.slice(0, 20);
    return items
      .map((item) => ({ item, score: scoreMatch(needle, `${item.label} ${item.subtitle ?? ''}`) }))
      .filter((entry) => entry.score > 0)
      .sort((a, b) => b.score - a.score)
      .slice(0, 20)
      .map((entry) => entry.item);
  }

  function run(item) {
    if (!item) return;
    closePalette();
    item.run();
  }

  function onKey(event) {
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      index = results.length ? (index + 1) % results.length : 0;
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      index = results.length ? (index - 1 + results.length) % results.length : 0;
    } else if (event.key === 'Enter') {
      event.preventDefault();
      run(results[index]);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      closePalette();
    }
  }

  function dateOf(ms) {
    if (!ms) return '';
    return new Date(ms).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: '2-digit' });
  }

  function kindLabel(item) {
    return $t(`palette.${item.kind}`);
  }
</script>

{#if $paletteOpen}
  <!-- svelte-ignore a11y-click-events-have-key-events -->
  <!-- svelte-ignore a11y-no-noninteractive-element-interactions -->
  <div class="overlay" role="presentation" on:click={closePalette}>
    <!-- svelte-ignore a11y-click-events-have-key-events -->
    <!-- svelte-ignore a11y-no-noninteractive-element-interactions -->
    <div class="palette" role="dialog" aria-modal="true" aria-label={$t('palette.title')} on:click|stopPropagation>
      <input
        bind:this={input}
        bind:value={query}
        class="search"
        type="text"
        spellcheck="false"
        autocomplete="off"
        placeholder={$t('palette.placeholder')}
        aria-label={$t('palette.placeholder')}
        on:keydown={onKey}
      />
      {#if results.length === 0}
        <p class="empty">{$t('palette.empty')}</p>
      {:else}
        <ul role="listbox">
          {#each results as item, i (item.kind + item.id)}
            <li>
              <button
                class:active={i === index}
                role="option"
                aria-selected={i === index}
                on:click={() => run(item)}
                on:mouseenter={() => (index = i)}
              >
                <span class="kind">{kindLabel(item)}</span>
                <span class="text">
                  <strong>{item.label}</strong>
                  {#if item.subtitle}<small>{item.subtitle}</small>{/if}
                </span>
                {#if i === index}<span class="enter">↵</span>{/if}
              </button>
            </li>
          {/each}
        </ul>
      {/if}
      <footer>{$t('palette.hint')}</footer>
    </div>
  </div>
{/if}

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 80;
    display: flex;
    justify-content: center;
    align-items: flex-start;
    padding: 12vh 1rem 1rem;
    background: rgba(4, 7, 11, 0.62);
    backdrop-filter: blur(2px);
  }

  .palette {
    width: min(640px, 100%);
    overflow: hidden;
    background: var(--panel);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-lg);
    box-shadow: 0 24px 80px rgba(0, 0, 0, 0.45);
  }

  .search {
    width: 100%;
    padding: 0.8rem 0.95rem;
    color: var(--text);
    background: var(--bg-elevated);
    border: 0;
    border-bottom: 1px solid var(--border);
    font-size: 0.95rem;
  }

  .search:focus {
    outline: none;
  }

  ul {
    max-height: min(52vh, 420px);
    margin: 0;
    padding: 0.3rem;
    overflow: auto;
    list-style: none;
  }

  li button {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    width: 100%;
    padding: 0.48rem 0.55rem;
    color: var(--text);
    text-align: left;
    background: transparent;
    border: 0;
    border-radius: var(--radius-sm);
    cursor: pointer;
  }

  li button.active {
    background: color-mix(in srgb, var(--blue) 14%, transparent);
  }

  .kind {
    flex: none;
    min-width: 4.6rem;
    padding: 0.1rem 0.3rem;
    color: var(--muted);
    border: 1px solid var(--border);
    border-radius: 4px;
    font-size: 0.62rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    text-align: center;
  }

  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }

  .text strong {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 0.82rem;
    font-weight: 500;
  }

  .text small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-size: 0.68rem;
  }

  .enter {
    margin-left: auto;
    color: var(--muted);
    font-size: 0.75rem;
  }

  .empty {
    margin: 0;
    padding: 1rem;
    color: var(--muted);
    font-size: 0.8rem;
  }

  footer {
    padding: 0.4rem 0.6rem;
    color: var(--faint);
    background: var(--bg);
    border-top: 1px solid var(--border);
    font-size: 0.68rem;
  }
</style>
