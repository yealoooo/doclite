# composables 放哪里

- 两个以上页面或组件用的放这里（`src/composables/useXxx.ts`）。
- 只给一个页面用的放在那个页面旁边（`views/<页面>/useXxx.ts`），只给一个组件用的放在组件旁边（如 `components/imageedit/useOpsEditor.ts`）。
- 从页面里抽出来的纯规则（不碰 Vue 的响应式）不叫 useXxx，放在页面旁边（如 `views/review/review-gate.ts`）；几个页面共用的放 `src/lib/`。
- 后来变成共用的再挪到这里。
