import type { TextKey } from '../i18n.svelte';

/** The home's electricity as the server sends it (internal/homey.Energy); what Homey does not have is absent. */
export interface Energy {
  /** From the grid now; negative while power goes back. */
  gridW?: number;
  solarW?: number;
  homeW?: number;
  /** Only without a smart meter. */
  devicesW?: number;
  today?: { importedKWh?: number; exportedKWh?: number; solarKWh?: number; homeKWh?: number };
}

export interface EnergyRow {
  label: TextKey;
  now: string;
  today: string;
}

export interface EnergyView {
  /** The home's own use, or what comes closest; absent when Homey has no total. */
  main?: { label: TextKey; value: string; unit: string; today: string };
  rows: EnergyRow[];
  /** Whether any row has a number for today. */
  hasToday: boolean;
}

const NONE = '–';
const KILO = 1000;

function numbers(value: unknown, keys: string[]): Record<string, number> {
  const out: Record<string, number> = {};
  if (typeof value !== 'object' || value === null) return out;
  for (const key of keys) {
    const n = (value as Record<string, unknown>)[key];
    if (typeof n === 'number' && Number.isFinite(n)) out[key] = n;
  }
  return out;
}

/** Reads the server's value; undefined for anything else than an object. */
export function readEnergy(value: unknown): Energy | undefined {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) return undefined;
  return {
    ...numbers(value, ['gridW', 'solarW', 'homeW', 'devicesW']),
    today: numbers((value as Record<string, unknown>).today, ['importedKWh', 'exportedKWh', 'solarKWh', 'homeKWh']),
  };
}

/** Power in whole watts, or from 1000 W on in kilowatts with one decimal. */
export function power(watts: number, locale: string): { value: string; unit: string } {
  const rounded = Math.round(watts);
  if (Math.abs(rounded) < KILO) return { value: new Intl.NumberFormat(locale).format(rounded), unit: 'W' };
  const format = new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  return { value: format.format(watts / KILO), unit: 'kW' };
}

function powerText(watts: number | undefined, locale: string): string {
  if (watts === undefined) return NONE;
  const { value, unit } = power(watts, locale);
  return `${value} ${unit}`;
}

function energyText(kwh: number | undefined, locale: string): string {
  if (kwh === undefined) return NONE;
  return `${new Intl.NumberFormat(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1 }).format(kwh)} kWh`;
}

/** What the widget shows, or undefined when Homey has no energy at all. */
export function energyView(energy: Energy, locale: string): EnergyView | undefined {
  const { gridW, solarW, homeW, devicesW, today = {} } = energy;
  const rows: EnergyRow[] = [];
  if (gridW !== undefined || today.importedKWh !== undefined) {
    const from = gridW === undefined ? undefined : Math.max(gridW, 0);
    rows.push({ label: 'homeyEnergyImport', now: powerText(from, locale), today: energyText(today.importedKWh, locale) });
  }
  // A home that never sends power back has no use for the row.
  if ((gridW ?? 0) < 0 || (today.exportedKWh ?? 0) > 0) {
    const to = gridW === undefined ? undefined : Math.max(-gridW, 0);
    rows.push({ label: 'homeyEnergyExport', now: powerText(to, locale), today: energyText(today.exportedKWh, locale) });
  }
  if (solarW !== undefined || (today.solarKWh ?? 0) > 0) {
    rows.push({ label: 'homeyEnergySolar', now: powerText(solarW, locale), today: energyText(today.solarKWh, locale) });
  }
  const mainW = homeW ?? devicesW;
  if (mainW === undefined && rows.length === 0) return undefined;
  return {
    ...(mainW === undefined
      ? {}
      : {
          main: {
            label: homeW === undefined ? ('homeyEnergyDevices' as const) : ('homeyEnergyHome' as const),
            ...power(mainW, locale),
            today: homeW !== undefined && today.homeKWh !== undefined ? energyText(today.homeKWh, locale) : '',
          },
        }),
    rows,
    hasToday: rows.some((row) => row.today !== NONE),
  };
}
