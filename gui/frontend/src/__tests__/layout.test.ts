import { describe, expect, it } from 'vitest';

async function readAppleCSS(): Promise<string> {
  const fsId = 'node:fs';
  const fs = (await import(/* @vite-ignore */ fsId)) as {
    readFileSync: (p: URL, enc: string) => string;
  };
  return fs.readFileSync(new URL('../styles/apple.css', import.meta.url), 'utf8');
}

describe('Responsive compact layout & solid tabbar cascade invariants', () => {
  it('places @media (max-width: 820px) after solid glass-mode desktop sidebar offsets', async () => {
    const appleCSS = await readAppleCSS();
    const solidToolbarIdx = appleCSS.indexOf('html[data-glass-mode="solid"] .toolbar {');
    const solidContentIdx = appleCSS.indexOf('html[data-glass-mode="solid"] .content {');
    const compactMediaIdx = appleCSS.indexOf('@media (max-width: 820px)');

    expect(solidToolbarIdx).toBeGreaterThan(-1);
    expect(solidContentIdx).toBeGreaterThan(-1);
    expect(compactMediaIdx).toBeGreaterThan(solidToolbarIdx);
    expect(compactMediaIdx).toBeGreaterThan(solidContentIdx);
  });

  it('docks solid-mode bottom tabbar flush edge-to-edge with sharp corners', async () => {
    const appleCSS = await readAppleCSS();
    const compactSlice = appleCSS.slice(appleCSS.indexOf('@media (max-width: 820px)'));
    const solidTabbarMatch = compactSlice.match(
      /html\[data-glass-mode="solid"\]\s+\.tabbar[^{]*\{([\s\S]*?)\}/,
    );
    expect(solidTabbarMatch).not.toBeNull();
    const block = solidTabbarMatch![1];
    expect(block).toContain('border-radius: 0;');
    expect(block).toContain('width: 100%;');
    expect(block).toContain('bottom: 0;');
  });
});
