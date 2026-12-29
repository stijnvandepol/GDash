import { describe, expect, it } from 'vitest';
import { energyView, power, readEnergy } from './homeyEnergy';

describe('readEnergy', () => {
  it('keeps numbers and refuses what is no object', () => {
    expect(readEnergy({ gridW: 430, solarW: null, today: { importedKWh: 2.9, homeKWh: 'x' } })).toEqual({ gridW: 430, today: { importedKWh: 2.9 } });
    expect(readEnergy({})).toEqual({ today: {} });
    for (const odd of [undefined, null, 'x', []]) expect(readEnergy(odd)).toBeUndefined();
  });
});

describe('power', () => {
  it('goes over to kilowatts at 1000 W', () => {
    expect(power(642.4, 'nl')).toEqual({ value: '642', unit: 'W' });
    expect(power(999.6, 'nl')).toEqual({ value: '1,0', unit: 'kW' });
    expect(power(3456, 'nl')).toEqual({ value: '3,5', unit: 'kW' });
  });
});

describe('energyView', () => {
  it('shows the home, the grid and the panels, now and today', () => {
    const view = energyView({ gridW: 430, solarW: 470, homeW: 900, today: { importedKWh: 2.9, exportedKWh: 0, solarKWh: 2.1, homeKWh: 5 } }, 'nl');
    expect(view?.main).toEqual({ label: 'homeyEnergyHome', value: '900', unit: 'W', today: '5,0 kWh' });
    expect(view?.rows).toEqual([
      { label: 'homeyEnergyImport', now: '430 W', today: '2,9 kWh' },
      { label: 'homeyEnergySolar', now: '470 W', today: '2,1 kWh' },
    ]);
  });

  it('turns a negative meter into power to the grid', () => {
    const view = energyView({ gridW: -1100, solarW: 1500, homeW: 400 }, 'en');
    expect(view?.rows.map((r) => [r.label, r.now])).toEqual([
      ['homeyEnergyImport', '0 W'],
      ['homeyEnergyExport', '1.1 kW'],
      ['homeyEnergySolar', '1.5 kW'],
    ]);
    expect(view?.hasToday).toBe(false);
  });

  it('leaves out the home when the server does, and names the devices without a meter', () => {
    expect(energyView({ gridW: 120, today: { importedKWh: 8 } }, 'en')?.main).toBeUndefined();
    expect(energyView({ devicesW: 210 }, 'en')).toEqual({ main: { label: 'homeyEnergyDevices', value: '210', unit: 'W', today: '' }, rows: [], hasToday: false });
  });

  it('is nothing without any number', () => {
    expect(energyView({ today: {} }, 'en')).toBeUndefined();
  });
});
