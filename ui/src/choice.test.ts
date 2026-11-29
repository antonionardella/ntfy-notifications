import { describe, expect, it } from 'vitest';

import { EMPTY, fromOption, toOption } from './choice';

describe('an option with an empty value', () => {
  it('is given a value the select can hold, and gets its own back', () => {
    expect(toOption('')).toBe(EMPTY);
    expect(fromOption(EMPTY)).toBe('');
    expect(toOption('bench-top')).toBe('bench-top');
    expect(fromOption('bench-top')).toBe('bench-top');
  });

  it('is never the empty string by the time it reaches the select', () => {
    // The empty value is "No camera", next to the cameras Connect knows.
    const values = ['', 'bench-top', 'mk4s cam'];
    for (const value of values) {
      expect(toOption(value)).not.toBe('');
    }
    expect(new Set(values.map(toOption)).size).toBe(values.length);
  });
});
