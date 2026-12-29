<script lang="ts">
  import type { Entry } from '../protocol';
  import { clock } from '../state.svelte';
  import { locale, t } from '../i18n.svelte';
  import { waitingText } from './waiting';
  import { energyView, readEnergy } from './homeyEnergy';

  let { entry }: { entry: Entry | undefined } = $props();

  const energy = $derived(readEnergy(entry?.value));
  const view = $derived(energy ? energyView(energy, locale()) : undefined);
  const stale = $derived(entry !== undefined && clock.now.getTime() > Date.parse(entry.staleAfter));
</script>

<div class="energy">
  {#if view}
    {#if view.main}
      <div class="main">
        <span class="figure">{view.main.value}</span>
        <span class="unit" class:stale>{view.main.unit}</span>
        <span class="label">{t(view.main.label)}</span>
        {#if view.main.today}<span class="label total">{view.main.today} {t('homeyEnergyToday')}</span>{/if}
      </div>
    {/if}
    {#if view.rows.length > 0}
      <table>
        <thead>
          <tr>
            <td></td>
            <th scope="col" class:stale>{t('homeyEnergyNow')}</th>
            {#if view.hasToday}<th scope="col">{t('homeyEnergyToday')}</th>{/if}
          </tr>
        </thead>
        <tbody>
          {#each view.rows as row (row.label)}
            <tr>
              <th scope="row">{t(row.label)}</th>
              <td>{row.now}</td>
              {#if view.hasToday}<td>{row.today}</td>{/if}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {:else}
    <span class="muted">{energy ? t('homeyEnergyNone') : waitingText(entry, 'homeyenergy')}</span>
  {/if}
</div>

<style>
  .energy {
    display: flex;
    flex-direction: column;
    justify-content: center;
    gap: 10px;
    width: 100%;
    min-width: 0;
  }
  .main {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    column-gap: 0.25em;
    font-size: 90px;
    font-size: min(90px, 15cqw, 26cqh);
    line-height: 1.05;
  }
  .figure {
    font-weight: var(--weight-figure);
    font-variant-numeric: tabular-nums;
    color: var(--text-primary);
  }
  .unit,
  .label {
    font-size: 0.4em;
    color: var(--text-muted);
    white-space: nowrap;
  }
  table {
    width: 100%;
    border-collapse: collapse;
    font-size: 30px;
    font-size: min(30px, 5.4cqw, 9.5cqh);
    line-height: 1.3;
    color: var(--text-primary);
    font-variant-numeric: tabular-nums;
  }
  th {
    font-weight: inherit;
    color: var(--text-muted);
  }
  tbody th {
    text-align: left;
  }
  thead th,
  td {
    padding-left: 0.6em;
    text-align: right;
    white-space: nowrap;
  }
  thead th {
    font-size: 0.8em;
  }
  .unit.stale,
  thead th.stale {
    color: var(--warning);
  }
  .muted {
    color: var(--text-muted);
    font-size: 38px;
  }
  /* A short tile keeps its height for the numbers: W and kWh already tell
     now from today. */
  @container (max-height: 260px) {
    .energy {
      gap: 4px;
    }
    .main {
      font-size: 60px;
      font-size: min(60px, 15cqw, 28cqh);
    }
    .total,
    thead {
      display: none;
    }
    table {
      font-size: 28px;
      font-size: min(28px, 6.6cqw, 14cqh);
    }
  }
</style>
