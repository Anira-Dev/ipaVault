import { describe, expect, it } from 'vitest';
import {
  extractAppIdFromSearch,
  formatAppleDeviceModel,
  formatBytes,
  formatCountryRegion,
  formatDeviceMetaLine,
  formatEta,
  formatPlatformLabel,
  formatPrice,
  formatSpeed,
  isDeviceOnline,
  joinBookmarkTags,
  maskEmail,
  maskEmailsInText,
  parseBookmarkTags,
  type AppInfo,
} from '../types';

describe('privacy redaction helpers', () => {
  it('masks email addresses while preserving domain', () => {
    expect(maskEmail('alice@icloud.com')).toBe('al***@icloud.com');
    expect(maskEmail('ab@example.com')).toBe('***@example.com');
    expect(maskEmail('a@b.cn')).toBe('***@b.cn');
    expect(maskEmail('  hello.world@gmail.com  ')).toBe('he***@gmail.com');
    expect(maskEmail('plainuser')).toBe('pl***');
    expect(maskEmail('xy')).toBe('***');
    expect(maskEmail('')).toBe('');
    expect(maskEmail(undefined)).toBe('');
  });

  it('masks emails in package paths and filenames without breaking extensions', () => {
    const winPath =
      'D:\\Anira\\Documents\\AppleSoftware\\微信读书_10.3.0_alice.dev@gmail.com.ipa';
    expect(maskEmailsInText(winPath, true)).toBe(
      'D:\\Anira\\Documents\\AppleSoftware\\微信读书_10.3.0_***@gmail.com.ipa',
    );
    expect(maskEmailsInText(winPath, false)).toBe(winPath);

    expect(maskEmailsInText('App_1.0_user@icloud.com.pkg', true)).toBe(
      'App_1.0_***@icloud.com.pkg',
    );
    expect(maskEmailsInText('Archive (bob+1@company.co.jp).zip', true)).toBe(
      'Archive (***@company.co.jp).zip',
    );
  });

  it('masks known identifiers case-insensitively and escapes regex metacharacters', () => {
    const text = 'Signed in as Alice+Test@iCloud.com (ID: real.user+1)';
    const masked = maskEmailsInText(text, true, ['alice+test@icloud.com', 'real.user+1']);
    expect(masked).toBe('Signed in as ***@icloud.com (ID: ***)');
    expect(masked).not.toContain('Alice+Test');
    expect(masked).not.toContain('real.user+1');
  });
});

describe('wireless and Apple device helpers', () => {
  it('determines online status for USB, Network, and Wireless devices', () => {
    expect(isDeviceOnline({ connectionType: 'USB' })).toBe(true);
    expect(isDeviceOnline({ connectionType: 'USB', online: false })).toBe(true);
    expect(isDeviceOnline({ connectionType: 'Network', online: false })).toBe(true);
    expect(isDeviceOnline({ connectionType: 'Wireless', online: true })).toBe(true);
    expect(isDeviceOnline({ connectionType: 'Wireless' })).toBe(true);
    expect(isDeviceOnline({ connectionType: 'Wireless', online: false })).toBe(false);
  });

  it('maps Apple hardware identifiers to friendly model names', () => {
    expect(formatAppleDeviceModel('iPhone18,3', 'iPhone')).toBe('iPhone 17');
    expect(formatAppleDeviceModel('iPhone18,1', 'iPhone')).toBe('iPhone 17 Pro');
    expect(formatAppleDeviceModel('iPhone18,2', 'iPhone')).toBe('iPhone 17 Pro Max');
    expect(formatAppleDeviceModel('iPhone18,4', 'iPhone')).toBe('iPhone Air');
    expect(formatAppleDeviceModel('iPhone18,5', 'iPhone')).toBe('iPhone 17e');
    expect(formatAppleDeviceModel('iPad16,3', 'iPad')).toBe('iPad Pro 11" (M4)');
    expect(formatAppleDeviceModel('iPhone99,1', 'iPhone')).toBe('iPhone99,1');
    expect(formatAppleDeviceModel('', 'iPad')).toBe('iPad');
    expect(formatAppleDeviceModel('', '')).toBe('iPhone');
  });

  it('formats device metadata line with OS name and omits empty OS version cleanly', () => {
    expect(
      formatDeviceMetaLine({ model: 'iPhone18,3', deviceClass: 'iPhone', osVersion: '27.3.1' }),
    ).toBe('iPhone 17 · iOS 27.3.1');
    expect(
      formatDeviceMetaLine({ model: 'iPad16,5', deviceClass: 'iPad', osVersion: '18.2' }),
    ).toBe('iPad Pro 13" (M4) · iPadOS 18.2');
    expect(
      formatDeviceMetaLine({ model: 'iPhone18,3', deviceClass: 'iPhone', osVersion: '' }),
    ).toBe('iPhone 17');
    expect(
      formatDeviceMetaLine({ model: '', deviceClass: 'iPad', osVersion: '18.0' }),
    ).toBe('iPad · iPadOS 18.0');
  });
});

describe('search, bookmarks, and formatting helpers', () => {
  it('extracts numeric App IDs from raw numbers and App Store URLs', () => {
    expect(extractAppIdFromSearch('444934666')).toBe(444934666);
    expect(extractAppIdFromSearch('  id444934666  ')).toBe(444934666);
    expect(
      extractAppIdFromSearch('https://apps.apple.com/cn/app/qq/id444934666?mt=8'),
    ).toBe(444934666);
    expect(
      extractAppIdFromSearch('https://apps.apple.com/us/app/wechat/id414478124'),
    ).toBe(414478124);
    expect(extractAppIdFromSearch('1234')).toBeNull();
    expect(extractAppIdFromSearch('WeChat')).toBeNull();
    expect(extractAppIdFromSearch('')).toBeNull();
  });

  it('parses and joins bookmark tags across English and Chinese separators', () => {
    expect(parseBookmarkTags('养老版, 无广告，经典、养老版 , ')).toEqual([
      '养老版',
      '无广告',
      '经典',
    ]);
    expect(joinBookmarkTags([' 养老版 ', '经典', '养老版'])).toBe('养老版, 经典');
    expect(parseBookmarkTags('')).toEqual([]);
  });

  it('formats sizes, speeds, ETAs, prices, platforms, and regions', () => {
    expect(formatBytes(0)).toBe('');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(250 * 1024 * 1024)).toBe('250 MB');
    expect(formatSpeed(24 * 1024 * 1024)).toBe('24.0 MB/s');

    expect(formatEta(500, 100, 'zh-CN')).toBe('剩余 5 秒');
    expect(formatEta(125 * 100, 100, 'zh-CN')).toBe('剩余 2 分 5 秒');
    expect(formatEta(3660 * 100, 100, 'en')).toBe('1h 1m left');
    expect(formatEta(0, 100, 'en')).toBe('');

    const freeApp: AppInfo = {
      id: 1,
      bundleID: 'com.example.free',
      name: 'FreeApp',
      version: '1.0',
      price: 0,
      formattedPrice: '免费',
    };
    expect(formatPrice(freeApp)).toBe('Free');
    expect(formatPrice({ ...freeApp, price: 6.99, formattedPrice: '$6.99' })).toBe('$6.99');
    expect(formatPrice({ ...freeApp, price: 12, formattedPrice: undefined })).toBe('12.00');

    expect(formatCountryRegion('us', 'zh-CN')).toBe('美国 (US)');
    expect(formatCountryRegion('CN', 'en')).toBe('China Mainland (CN)');
    expect(formatCountryRegion('XX', 'en')).toBe('XX');
    expect(formatCountryRegion('', 'zh-CN')).toBe('未知地区');

    expect(formatPlatformLabel('iphone')).toBe('iOS');
    expect(formatPlatformLabel('ipad')).toBe('iPadOS');
    expect(formatPlatformLabel('macos')).toBe('macOS');
    expect(formatPlatformLabel('appletv')).toBe('tvOS');
    expect(formatPlatformLabel('watchos')).toBe('watchOS');
    expect(formatPlatformLabel('visionos')).toBe('visionOS');
  });
});
