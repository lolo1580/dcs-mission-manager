<script>
  /**
   * Route-level code splitting: the panel is fetched the first time its route is
   * opened, so the initial bundle stays small. A skeleton covers the short load.
   */
  import { onMount } from 'svelte';
  import Skeleton from './ui/Skeleton.svelte';

  export let load;

  let component = null;
  let error = '';

  onMount(async () => {
    try {
      const module = await load();
      component = module.default;
    } catch (err) {
      error = String(err?.message ?? err);
    }
  });
</script>

{#if component}
  <svelte:component this={component} />
{:else if error}
  <div class="panel"><p class="error">{error}</p></div>
{:else}
  <div class="panel"><Skeleton lines={8} /></div>
{/if}

<style>
  .error {
    color: var(--danger, #ff6b6b);
    margin: 0;
  }
</style>
