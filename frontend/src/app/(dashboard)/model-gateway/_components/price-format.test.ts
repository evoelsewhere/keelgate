import { describe, expect, it } from 'vitest';
import { formatPrice, nonTokenUnit } from './price-format';

describe('formatPrice', () => {
  it.each([
    [15, '$15.00'],
    [3, '$3.00'],
    [0.1, '$0.10'],
    [0.099999, '$0.10'],
    [0.0375, '$0.0375'],
    [0.005, '$0.005'],
    [0.00000123, '$0.00000123'],
    [0.012345, '$0.01235'],
    [0, '$0.00'],
  ])('writes %f as %s', (price, text) => {
    expect(formatPrice(price)).toBe(text);
  });
});

describe('nonTokenUnit', () => {
  it('names the unit where one is known', () => {
    expect(nonTokenUnit({ image_output_cost: 0.04 })).toBe('By image');
    expect(nonTokenUnit({ second_input_cost: 0.001 })).toBe('By second');
    expect(nonTokenUnit({ request_input_cost: 0.001 })).toBe('By request');
    expect(nonTokenUnit({})).toBe('Not by tokens');
  });
});
