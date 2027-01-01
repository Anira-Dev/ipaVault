import { describe, expect, it } from 'vitest';
import { messages, setLanguagePreference, t, type MessageKey } from '../i18n';

function extractPlaceholders(text: string): string[] {
  const matches = text.match(/\{[a-zA-Z0-9_]+\}/g) || [];
  return Array.from(new Set(matches)).sort();
}

describe('i18n dictionary integrity', () => {
  const zhKeys = Object.keys(messages['zh-CN']).sort();
  const enKeys = Object.keys(messages.en).sort();

  it('keeps zh-CN and en message keys in exact 1-to-1 parity', () => {
    const missingInEn = zhKeys.filter((k) => !(k in messages.en));
    const missingInZh = enKeys.filter((k) => !(k in messages['zh-CN']));
    expect(missingInEn).toEqual([]);
    expect(missingInZh).toEqual([]);
  });

  it('ensures every translation value is non-empty and shares identical placeholders', () => {
    for (const key of enKeys as MessageKey[]) {
      const zhVal = messages['zh-CN'][key];
      const enVal = messages.en[key];
      expect(zhVal.trim().length, `zh-CN key "${key}" must not be empty`).toBeGreaterThan(0);
      expect(enVal.trim().length, `en key "${key}" must not be empty`).toBeGreaterThan(0);
      expect(
        extractPlaceholders(zhVal),
        `placeholder mismatch for i18n key "${key}"`,
      ).toEqual(extractPlaceholders(enVal));
    }
  });

  it('switches locale and interpolates template parameters', () => {
    setLanguagePreference('zh-CN');
    expect(t('account.signedInAs', { name: 'Anira' })).toBe('已登录：Anira');

    setLanguagePreference('en');
    expect(t('account.signedInAs', { name: 'Anira' })).toBe('Signed in as Anira');
    expect(t('downloads.versionsCount', { count: 3 })).toBe('3 versions');

    setLanguagePreference('auto');
  });
});
