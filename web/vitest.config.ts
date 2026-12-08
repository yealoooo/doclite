// 单元测试（Vitest，`npm test`）：沿用 vite.config.ts 的别名、define、插件（.vue 也能测）。
// 测试文件放在源码旁边（foo.test.ts），共用的假实现在 src/test/。不起服务、不连网，全在 happy-dom 里跑。
import { defineConfig, mergeConfig } from 'vitest/config'

import viteConfig from './vite.config.ts'

export default mergeConfig(
  viteConfig,
  defineConfig({
    test: {
      environment: 'happy-dom',
      include: ['src/**/*.test.ts'],
      clearMocks: true,
      restoreMocks: true,
      unstubGlobals: true,
    },
  }),
)
