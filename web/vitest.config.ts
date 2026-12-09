// 单元测试（Vitest，`npm test`）：沿用 vite.config.ts 的别名、define、插件（.vue 也能测）。
// 测试文件放在源码旁边（foo.test.ts），共用的假实现在 src/test/。不起服务、不连网。默认在 node 里跑（现有的测试都
// 不碰 DOM，建 happy-dom 环境占了大半时间）；要挂组件、用 DOM 的测试文件开头写 `// @vitest-environment happy-dom`。
import { defineConfig, mergeConfig } from 'vitest/config'

import viteConfig from './vite.config.ts'

export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      environment: 'node',
      include: ['src/**/*.test.ts'],
      clearMocks: true,
      restoreMocks: true,
      unstubGlobals: true,
    },
  }),
)
