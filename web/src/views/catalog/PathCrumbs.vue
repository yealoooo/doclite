<script setup lang="ts">
// 归类页两栏分隔条下面的路径：从上到下的名字，最后一段是选中的（加粗），前面的点一下跳上去。没有 items 时显示 `placeholder`。
import { ChevronRightIcon } from '@lucide/vue'

const props = defineProps<{
  items: { id: string; name: string }[]
  placeholder?: string
}>()

const emit = defineEmits<{ select: [id: string] }>()
</script>

<template>
  <nav class="flex min-w-0 flex-1 items-center gap-0.5 text-xs whitespace-nowrap text-muted-foreground" aria-label="路径">
    <span v-if="!props.items.length" class="truncate px-1.5">{{ props.placeholder }}</span>
    <template v-for="(c, i) in props.items" :key="c.id">
      <ChevronRightIcon v-if="i > 0" class="size-3 shrink-0 text-faint" aria-hidden="true" />
      <span
        v-if="i === props.items.length - 1"
        class="min-w-0 truncate px-1.5 font-medium text-foreground"
        :title="c.name"
        aria-current="location"
      >{{ c.name }}</span>
      <button
        v-else
        type="button"
        class="max-w-40 min-w-6 shrink-[4] truncate rounded-[5px] px-1.5 py-0.5 hover:bg-fill hover:text-foreground"
        :title="c.name"
        @click="emit('select', c.id)"
      >{{ c.name }}</button>
    </template>
  </nav>
</template>
