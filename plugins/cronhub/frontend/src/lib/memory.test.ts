/// <reference types="vitest/globals" />
import { formatMemory, isValidMemoryInput, memoryInputText, parseMemorySize } from './memory';

describe('parseMemorySize', () => {
  it('reads sizes with binary units, the way runner.json does', () => {
    expect(parseMemorySize('4G')).toBe(4 * 1024 ** 3);
    expect(parseMemorySize('512M')).toBe(512 * 1024 ** 2);
    expect(parseMemorySize('1.5 GiB')).toBe(1.5 * 1024 ** 3);
    expect(parseMemorySize('2tb')).toBe(2 * 1024 ** 4);
    expect(parseMemorySize(' 67108864 ')).toBe(67108864);
  });
  it('refuses anything else', () => {
    for (const bad of ['', 'G', '-1G', '1K', '1.5', '1..5G', '4 GB extra', '0', '0G', 'abc', '1e9']) expect(parseMemorySize(bad)).toBeNull();
  });
});

describe('isValidMemoryInput', () => {
  it('accepts empty and sizes from 64 MiB to 1 TiB', () => {
    for (const ok of ['', '  ', '64M', '4G', '1T', '1024G']) expect(isValidMemoryInput(ok)).toBe(true);
  });
  it('refuses below and above the bounds and non-sizes', () => {
    for (const bad of ['63M', '1M', '1025G', '2T', 'lots', '67108863']) expect(isValidMemoryInput(bad)).toBe(false);
  });
});

describe('memoryInputText and formatMemory', () => {
  it('writes an exact unit back into the form and a readable size on screen', () => {
    expect(memoryInputText(4 * 1024 ** 3)).toBe('4G');
    expect(memoryInputText(512 * 1024 ** 2)).toBe('512M');
    expect(memoryInputText(1024 ** 4)).toBe('1T');
    expect(memoryInputText(67108865)).toBe('67108865');
    expect(memoryInputText(null)).toBe('');
    expect(parseMemorySize(memoryInputText(1610612736))).toBe(1610612736);
    expect(formatMemory(4 * 1024 ** 3)).toBe('4 GiB');
    expect(formatMemory(1.5 * 1024 ** 3)).toBe('1.5 GiB');
    expect(formatMemory(512 * 1024 ** 2)).toBe('512 MiB');
    expect(formatMemory(1024 ** 4)).toBe('1 TiB');
    expect(formatMemory(null)).toBe('—');
  });
});
