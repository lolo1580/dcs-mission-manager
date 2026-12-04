<script>
  import { onMount } from 'svelte';
  import Card from './ui/Card.svelte';
  import Badge from './ui/Badge.svelte';
  import EmptyState from './ui/EmptyState.svelte';
  import Skeleton from './ui/Skeleton.svelte';
  import Modal from './ui/Modal.svelte';
  import { schoolAPI } from './school.js';
  import { renderMarkdown } from './markdown.js';
  import { t, lang } from './i18n.js';

  let pending = [];
  let taxonomy = [];
  let revisions = [];
  let loading = true;
  let error = '';
  let saving = false;
  let form = { kind: 'domain', slug: '', labelFr: '', labelEn: '', position: 0 };
  let previewOpen = false;
  let previewLoading = false;
  let previewError = '';
  let previewItem = null;
  let previewRevision = null;

  $: domains = taxonomy.filter((entry) => entry.kind === 'domain');
  $: eras = taxonomy.filter((entry) => entry.kind === 'era');

  function label(entry) {
    return $lang === 'fr' ? entry.labelFr : entry.labelEn;
  }

  function statusTone(status) {
    if (status === 'published') return 'green';
    if (status === 'rejected') return 'red';
    if (status === 'pending') return 'amber';
    return 'neutral';
  }

  function dateOf(ms) {
    return ms ? new Date(ms).toLocaleString() : '—';
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const [queue, tax, history] = await Promise.all([
        schoolAPI.pending(),
        schoolAPI.taxonomy(),
        schoolAPI.revisions(),
      ]);
      pending = queue.items ?? [];
      taxonomy = tax.taxonomy ?? [];
      revisions = history.revisions ?? [];
    } catch (err) {
      error = err.message;
    } finally {
      loading = false;
    }
  }

  async function review(item, decision) {
    let note = '';
    if (decision === 'reject') {
      const answer = prompt($t('admin.school.reason'));
      if (answer === null) return;
      note = answer;
    }
    try {
      await schoolAPI.review(item.uid, decision, note);
      await load();
    } catch (err) {
      error = err.message;
    }
  }

  async function openPreview(item) {
    previewOpen = true;
    previewLoading = true;
    previewError = '';
    previewItem = null;
    previewRevision = null;
    try {
      const [current, rev] = await Promise.all([schoolAPI.item(item.uid), schoolAPI.revision(item.uid)]);
      previewItem = current.item;
      previewRevision = rev.revision;
    } catch (err) {
      previewError = err.message;
    } finally {
      previewLoading = false;
    }
  }

  async function decidePreview(decision) {
    if (!previewItem) return;
    await review(previewItem, decision);
    previewOpen = false;
  }

  async function addTaxonomy() {
    error = '';
    saving = true;
    try {
      await schoolAPI.saveTaxonomy({
        ...form,
        slug: form.slug.trim().toLowerCase(),
        labelFr: form.labelFr.trim(),
        labelEn: form.labelEn.trim(),
        position: Number(form.position) || 0,
      });
      form = { kind: 'domain', slug: '', labelFr: '', labelEn: '', position: 0 };
      await load();
    } catch (err) {
      error = err.message;
    } finally {
      saving = false;
    }
  }

  async function removeTaxonomy(entry) {
    if (!confirm($t('admin.school.confirmDelete', { name: label(entry) }))) return;
    try {
      await schoolAPI.deleteTaxonomy(entry.id);
      await load();
    } catch (err) {
      error = err.message;
    }
  }

  onMount(load);
</script>

<div class="school-admin">
  {#if error}<p class="error">{$t('admin.school.error', { detail: error })}</p>{/if}

  <Card title={$t('admin.school.pending')} subtitle={$t('admin.school.pendingHint')}>
    {#if loading}
      <Skeleton lines={4} />
    {:else if pending.length === 0}
      <EmptyState title={$t('admin.school.noPending')} message="" />
    {:else}
      <ul class="pending">
        {#each pending as item (item.uid)}
          <li>
            <div>
              <div class="line">
                <strong>{item.title}</strong>
                <Badge tone="blue">{item.kind}</Badge>
                {#if item.revisionPending}<Badge tone="amber">{$t('admin.school.revision')}</Badge>{/if}
              </div>
              <span>{item.author ? $t('school.by', { name: item.author }) : ''} {item.summary ? `· ${item.summary}` : ''}</span>
            </div>
            <div class="actions">
              {#if item.revisionPending}
                <button class="btn ghost" on:click={() => openPreview(item)}>{$t('admin.school.preview')}</button>
              {/if}
              <button class="btn primary" on:click={() => review(item, 'approve')}>{$t('admin.school.approve')}</button>
              <button class="btn danger" on:click={() => review(item, 'reject')}>{$t('admin.school.reject')}</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </Card>

  <Card title={$t('admin.school.taxonomy')} subtitle={$t('admin.school.taxonomyHint')}>
    <form class="tax-form" on:submit|preventDefault={addTaxonomy}>
      <select bind:value={form.kind}>
        <option value="domain">{$t('admin.school.kindDomain')}</option>
        <option value="era">{$t('admin.school.kindEra')}</option>
      </select>
      <input bind:value={form.slug} placeholder={$t('admin.school.slug')} required />
      <input bind:value={form.labelFr} placeholder={$t('admin.school.labelFr')} required />
      <input bind:value={form.labelEn} placeholder={$t('admin.school.labelEn')} required />
      <input bind:value={form.position} type="number" min="0" placeholder="#" />
      <button class="btn primary" type="submit" disabled={saving}>{$t('admin.school.add')}</button>
    </form>

    {#if taxonomy.length === 0}
      <EmptyState title={$t('admin.school.noTaxonomy')} message="" />
    {:else}
      <div class="taxonomy">
        <div>
          <h3>{$t('admin.school.kindDomain')}</h3>
          <ul>
            {#each domains as entry (entry.id)}
              <li>
                <span>{label(entry)} <small>{entry.slug}</small></span>
                <button class="btn ghost small" on:click={() => removeTaxonomy(entry)}>×</button>
              </li>
            {/each}
          </ul>
        </div>
        <div>
          <h3>{$t('admin.school.kindEra')}</h3>
          <ul>
            {#each eras as entry (entry.id)}
              <li>
                <span>{label(entry)} <small>{entry.slug}</small></span>
                <button class="btn ghost small" on:click={() => removeTaxonomy(entry)}>×</button>
              </li>
            {/each}
          </ul>
        </div>
      </div>
    {/if}
  </Card>

  <Card title={$t('admin.school.history')} subtitle={$t('admin.school.historyHint')}>
    {#if revisions.length === 0}
      <EmptyState title={$t('admin.school.noHistory')} message="" />
    {:else}
      <table class="history">
        <thead>
          <tr><th>{$t('admin.school.date')}</th><th>{$t('admin.school.content')}</th><th>{$t('admin.school.status')}</th><th>{$t('admin.school.author')}</th><th>{$t('admin.school.note')}</th></tr>
        </thead>
        <tbody>
          {#each revisions as revision (revision.id)}
            <tr>
              <td>{dateOf(revision.createdAt)}</td>
              <td><strong>{revision.title}</strong></td>
              <td><Badge tone={statusTone(revision.status)}>{revision.status}</Badge></td>
              <td>{revision.author || '—'}</td>
              <td>{revision.reviewNote || '—'}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </Card>

  <Modal bind:open={previewOpen} title={$t('admin.school.preview')} subtitle={$t('admin.school.previewHint')} wide on:close={() => (previewOpen = false)}>
    {#if previewLoading}
      <Skeleton lines={8} />
    {:else if previewError}
      <p class="error">{$t('admin.school.error', { detail: previewError })}</p>
    {:else if previewItem && previewRevision}
      <div class="compare">
        <section class="preview-block">
          <h3>{$t('admin.school.publishedVersion')}</h3>
          <strong>{previewItem.title}</strong>
          {#if previewItem.summary}<p class="summary">{previewItem.summary}</p>{/if}
          <div class="md">{@html renderMarkdown(previewItem.bodyMd)}</div>
          {#if previewItem.specs?.length}
            <ul class="specs">
              {#each previewItem.specs as spec (spec.label)}<li><span>{spec.label}</span>{spec.value} {spec.unit ?? ''}</li>{/each}
            </ul>
          {/if}
        </section>
        <section class="preview-block proposed">
          <h3>{$t('admin.school.proposedVersion')}</h3>
          <strong>{previewRevision.title}</strong>
          {#if previewRevision.summary}<p class="summary">{previewRevision.summary}</p>{/if}
          <div class="md">{@html renderMarkdown(previewRevision.bodyMd)}</div>
          {#if previewRevision.specs?.length}
            <ul class="specs">
              {#each previewRevision.specs as spec (spec.label)}<li><span>{spec.label}</span>{spec.value} {spec.unit ?? ''}</li>{/each}
            </ul>
          {/if}
          {#if previewRevision.questions?.length}
            <p class="summary">{$t('culture.questions')}: {previewRevision.questions.length}</p>
          {/if}
        </section>
      </div>
    {:else}
      <EmptyState title={$t('admin.school.noRevision')} message="" />
    {/if}
    <svelte:fragment slot="footer">
      <button class="btn ghost" on:click={() => (previewOpen = false)}>{$t('common.cancel')}</button>
      <button class="btn danger" on:click={() => decidePreview('reject')}>{$t('admin.school.reject')}</button>
      <button class="btn primary" on:click={() => decidePreview('approve')}>{$t('admin.school.approve')}</button>
    </svelte:fragment>
  </Modal>
</div>

<style>
  .school-admin {
    display: flex;
    flex-direction: column;
    gap: 0.8rem;
  }
  .pending {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  .pending li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.7rem;
    padding: 0.45rem 0.55rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--bg-elevated);
  }
  .pending li > div {
    min-width: 0;
  }
  .pending span {
    color: var(--muted);
    font-size: 0.75rem;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    flex-wrap: wrap;
  }
  .actions {
    display: flex;
    gap: 0.35rem;
    flex: none;
  }
  .tax-form {
    display: grid;
    grid-template-columns: 130px 1fr 1fr 1fr 70px auto;
    gap: 0.35rem;
    margin-bottom: 0.7rem;
  }
  .tax-form input,
  .tax-form select {
    padding: 0.35rem 0.5rem;
    border-radius: var(--radius);
    border: 1px solid var(--border);
    background: var(--bg-elevated);
    color: var(--text);
    font: inherit;
  }
  .taxonomy {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 1rem;
  }
  .taxonomy h3 {
    margin: 0 0 0.3rem;
    font-size: 0.8rem;
    color: var(--muted);
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .taxonomy ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
  }
  .taxonomy li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.4rem;
    padding: 0.2rem 0.35rem;
    border-radius: var(--radius);
    background: var(--bg-elevated);
    font-size: 0.8rem;
  }
  .taxonomy small {
    color: var(--muted);
  }
  .btn.small {
    padding: 0.05rem 0.4rem;
  }
  .compare {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.8rem;
  }
  .preview-block {
    border: 1px solid var(--border);
    border-radius: var(--radius);
    padding: 0.6rem 0.7rem;
    background: var(--bg-elevated);
    min-width: 0;
  }
  .preview-block.proposed {
    border-color: color-mix(in srgb, var(--amber) 45%, var(--border));
  }
  .preview-block h3 {
    margin: 0 0 0.4rem;
    color: var(--muted);
    font-size: 0.72rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .preview-block .summary {
    margin: 0.25rem 0;
    color: var(--muted);
    font-size: 0.8rem;
  }
  .preview-block .md {
    max-height: 40vh;
    overflow-y: auto;
    font-size: 0.82rem;
    line-height: 1.5;
    margin-top: 0.4rem;
  }
  .preview-block .md :global(p) {
    margin: 0.4rem 0;
  }
  .preview-block .specs {
    list-style: none;
    margin: 0.4rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    font-size: 0.78rem;
  }
  .preview-block .specs li span {
    color: var(--muted);
    margin-right: 0.35rem;
  }
  .history {
    width: 100%;
    border-collapse: collapse;
    font-size: 0.78rem;
  }
  .history th,
  .history td {
    text-align: left;
    padding: 0.35rem 0.45rem;
    border-bottom: 1px solid var(--border);
    vertical-align: top;
  }
  .history th {
    color: var(--muted);
    font-weight: 500;
  }
  .history td {
    color: var(--text);
  }
  .error {
    margin: 0;
    color: var(--red);
  }
  @media (max-width: 800px) {
    .compare {
      grid-template-columns: 1fr;
    }
    .tax-form,
    .taxonomy {
      grid-template-columns: 1fr;
    }
  }
</style>
