<script setup lang="ts">
// 页面顶上的工具栏（M17，requirements 5.13）：高 52px、下面一条细线。左边标题（默认取当前路由对应菜单的名字）和
// 当前位置（meta 插槽），中间可以放一个居中的切换（center 插槽），右边是这一页的操作（actions 插槽，最多一个蓝色按钮）。
// M17-5b 加了两个可选插槽：lead（标题前面，放后退、前进）、title（替换标题的文字，插槽参数 text 是默认的标题）。
// dense 以前是矮一点的版本，现在所有页面一样高，留着这个属性只是不用改各页。
import { computed } from 'vue'
import { useRoute } from 'vue-router'

import { menuName } from '@/lib/menu-icons'
import { useSessionStore } from '@/stores/session'

const props = defineProps<{ title?: string; dense?: boolean }>()

const route = useRoute()
const session = useSessionStore()
const text = computed(() => {
  if (props.title != null) return props.title
  const m = session.menuForPath(route.path)
  return m ? menuName(m) : ''
})
</script>

<template>
  <header class="relative flex h-[52px] shrink-0 items-center gap-2.5 border-b px-4">
    <slot name="lead" />
    <h1 class="mr-1 shrink-0 text-[15px] font-semibold text-foreground"><slot name="title" :text="text">{{ text }}</slot></h1>
    <slot name="meta" />
    <div class="flex-1" />
    <div v-if="$slots.center" class="absolute top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2">
      <slot name="center" />
    </div>
    <slot name="actions" />
  </header>
</template>
