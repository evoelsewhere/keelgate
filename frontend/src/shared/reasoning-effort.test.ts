import { describe, expect, it } from 'vitest';
import { effortForModel } from './reasoning-effort';

describe('effortForModel', () => {
  const model = { reasoning_efforts: ['low', 'high'] as const };

  it('keeps a level the model takes', () => {
    expect(effortForModel('high', { reasoning_efforts: [...model.reasoning_efforts] })).toEqual({
      effort: 'high',
    });
  });

  it('goes back to the default for a level the model does not take, and names it', () => {
    expect(effortForModel('max', { reasoning_efforts: [...model.reasoning_efforts] })).toEqual({
      effort: '',
      dropped: 'max',
    });
    expect(effortForModel('low', {})).toEqual({ effort: '', dropped: 'low' });
    expect(effortForModel('low', undefined)).toEqual({ effort: '', dropped: 'low' });
  });

  it('keeps the default without saying anything', () => {
    expect(effortForModel('', {})).toEqual({ effort: '' });
  });
});
