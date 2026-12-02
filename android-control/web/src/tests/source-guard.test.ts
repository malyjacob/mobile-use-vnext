import { describe, expect, it } from 'vitest';

// Vite 以 ?raw 原样读取源码文本；glob 相对本文件所在目录展开，`./` 命中 src/tests/，
// 因此测试文件自身不参与扫描，断言用的禁用字符串不会误伤本守卫。
const sources = import.meta.glob<string>('../**/*.{ts,tsx}', {
  query: '?raw', import: 'default', eager: true,
});

const files = Object.entries(sources).filter(([path]) => !path.startsWith('./') && !path.includes('/tests/'));

const forbidden = [
  ['dangerouslySetInnerHTML', /dangerouslySetInnerHTML/],
  ['innerHTML', /\binnerHTML\b/],
  ['insertAdjacentHTML', /insertAdjacentHTML/],
  ['eval(', /\beval\s*\(/],
  ['new Function', /\bnew\s+Function\b/],
] as const;

// 接入密钥只允许经 ControlUI.accessToken 单次进入页面内存；快照/投影源码不得引用
// 令牌字段名，避免有人把令牌塞回 Snapshot、运行摘要或页面状态。
const credentialField = /(?:access_token|internal_token|agent_token|mcp_token|shizuku\.token)/;

describe('源码安全守卫', () => {
  it('扫描范围覆盖 Web SPA 源码', () => {
    // 防止 glob 失效后守卫静默空转。
    expect(files.length).toBeGreaterThanOrEqual(8);
    expect(files.map(([path]) => path)).toContain('../App.tsx');
    expect(files.map(([path]) => path)).toContain('../bridge/mock.ts');
  });

  it.each(forbidden)('src 下的源码不含 %s', (needle, pattern) => {
    const offenders = files.filter(([, source]) => pattern.test(source)).map(([path]) => path);
    expect(offenders, `${needle} 出现在：${offenders.join(', ')}`).toEqual([]);
  });

  it('快照与页面源码不引用令牌字段名', () => {
    const offenders = files.filter(([, source]) => credentialField.test(source)).map(([path]) => path);
    expect(offenders, `令牌字段名出现在：${offenders.join(', ')}`).toEqual([]);
  });
});
