<script setup lang="ts">
// 图像处理页"保存…"落下的面板（requirements 5.12"图像处理页 /image"，Mockup doclite-image-review-redesign.html）：
// - 范围：这一页 / 选中的 n 页 / 全部 n 页（由页面给，只有一页时只有"这一页"）；
// - 保存到：来源是项目——原位置（每页一个新版本）/ 其他文件夹（FolderPicker，可以新建；结果当新文件传进去，原页不动）；
//   来源是本机——项目文件夹 / 下载到本机（系统对话框选文件夹，imageops_pick_output_dir）；
// - 范围不止一页、又有手画的框或手拖的角度时写明它们只用于当前这一页；保存到原位置、范围里有已驳回的页时写"保存后回去再审"。
// 点"保存"只把选好的范围和去向交给页面（页面开始一批）。
// 截图脚本用的属性：data-testid=save-sheet（data-scope、data-dest）；save-scope（data-scope）；save-dest（data-dest、data-on）、
// save-dest-detail；save-pick-folder、save-pick-dir；save-manual-note、save-rejected-note、save-nothing-note；save-confirm、save-cancel。
import { LoaderCircleIcon } from '@lucide/vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'

import type { FolderItem } from '@/api/types'
import FolderPicker, { type PickedFolder } from '@/components/files/FolderPicker.vue'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { Dest } from '@/lib/image-batch'
import { editShellErrorText } from '@/lib/image-edit'
import { pickOutputDir } from '@/lib/image-edit-bridge'
import NewFolderDialog from '@/views/scan/NewFolderDialog.vue'

export type ScopeKey = 'one' | 'selected' | 'all'
export interface ScopeOption {
  key: ScopeKey
  label: string
  /** 这个范围里有几页。 */
  count: number
  /** 其中已驳回的页数。 */
  rejected: number
}

const props = defineProps<{
  /** 来源：项目里的页，还是本机图片。 */
  kind: 'project' | 'local'
  scopes: ScopeOption[]
  /** 打开时选哪个范围。 */
  defaultScope: ScopeKey
  /** 有没有操作（保存到原位置时没有操作就没有可存的）。 */
  hasOps: boolean
  /** 有手画的裁剪框、擦除框或手拖的角度。 */
  hasManual: boolean
  project: { id: string; root_folder_id: string; project_name: string }
  /** 项目来源时当前的文件夹（选"其他文件夹"时从它开始）。 */
  folderId: string | null
  /** 正在开始这一批。 */
  starting: boolean
}>()
const open = defineModel<boolean>('open', { required: true })
const emit = defineEmits<{ save: [choice: { scope: ScopeKey; dest: Dest }] }>()

type DestKey = 'inplace' | 'folder' | 'local'
const scope = ref<ScopeKey>('one')
const dest = ref<DestKey>('inplace')
const folder = ref<PickedFolder | null>(null)
const dir = ref<{ token: string; path: string } | null>(null)

watch(open, (v) => {
  if (!v) return
  scope.value = props.scopes.some((s) => s.key === props.defaultScope) ? props.defaultScope : 'one'
  const first: DestKey = props.kind === 'project' ? 'inplace' : 'folder'
  if (!(props.kind === 'project' ? ['inplace', 'folder'] : ['folder', 'local']).includes(dest.value)) dest.value = first
})

const chosen = computed(() => props.scopes.find((s) => s.key === scope.value) ?? props.scopes[0] ?? null)

const OPTIONS = computed<{ key: DestKey; label: string; detail: string; pick: boolean }[]>(() =>
  props.kind === 'project'
    ? [
        { key: 'inplace', label: '原位置', detail: '成为新版本，旧版本可恢复', pick: false },
        { key: 'folder', label: '其他文件夹', detail: folder.value ? folder.value.path : '原页不动', pick: true },
      ]
    : [
        { key: 'folder', label: '项目文件夹', detail: folder.value ? folder.value.path : '', pick: true },
        { key: 'local', label: '下载到本机', detail: dir.value?.path ?? '', pick: true },
      ],
)

// ---------- 选文件夹 ----------

const pickerOpen = ref(false)
const picking = ref(false)

async function pick(key: DestKey) {
  dest.value = key
  if (key === 'folder') {
    pickerOpen.value = true
    return
  }
  if (key !== 'local' || picking.value) return
  picking.value = true
  try {
    const r = await pickOutputDir()
    if (!r.cancelled && r.dir_token && r.path) dir.value = { token: r.dir_token, path: r.path }
  } catch (e) {
    toast.error(editShellErrorText(e))
  } finally {
    picking.value = false
  }
}

function choose(key: DestKey) {
  dest.value = key
  // 还没选过去哪儿：直接打开选择。
  if ((key === 'folder' && !folder.value) || (key === 'local' && !dir.value)) void pick(key)
}

const newFolderOpen = ref(false)
const newFolderParent = ref<{ id: string; path: string } | null>(null)
let pickerApi: { refresh: (id: string) => Promise<void>; select: (id: string) => Promise<void> } | null = null

function askNewFolder(selected: PickedFolder | null, api: NonNullable<typeof pickerApi>) {
  newFolderParent.value = selected ? { id: selected.id, path: selected.path } : { id: props.project.root_folder_id, path: '/' }
  pickerApi = api
  newFolderOpen.value = true
}
async function onFolderCreated(f: FolderItem) {
  if (pickerApi && f.parent_id) {
    await pickerApi.refresh(f.parent_id)
    await pickerApi.select(f.id)
  }
}

// ---------- 保存 ----------

const target = computed<Dest | null>(() => {
  if (dest.value === 'inplace') return { type: 'inplace' }
  if (dest.value === 'folder') return folder.value ? { type: 'folder', folderId: folder.value.id } : null
  return dir.value ? { type: 'local', dirToken: dir.value.token } : null
})
/** 保存到原位置、又没有操作：没有可存的。 */
const nothing = computed(() => dest.value === 'inplace' && !props.hasOps)
const canSave = computed(() => !!chosen.value && !!target.value && !nothing.value && !props.starting)

function submit() {
  if (!canSave.value || !chosen.value || !target.value) return
  emit('save', { scope: chosen.value.key, dest: target.value })
}
</script>

<template>
  <Dialog v-model:open="open">
    <DialogContent class="grid-cols-[minmax(0,1fr)] gap-3 sm:max-w-[400px]" data-testid="save-sheet" :data-scope="scope" :data-dest="dest">
      <DialogHeader>
        <DialogTitle>保存</DialogTitle>
        <DialogDescription class="sr-only">选范围和保存到哪里</DialogDescription>
      </DialogHeader>

      <div class="ui-seg w-full!" role="radiogroup" aria-label="范围">
        <button
          v-for="s in props.scopes"
          :key="s.key"
          type="button"
          role="radio"
          class="flex-1"
          :aria-checked="scope === s.key"
          data-testid="save-scope"
          :data-scope="s.key"
          @click="scope = s.key"
        >{{ s.label }}</button>
      </div>

      <div class="flex flex-col" role="radiogroup" aria-label="保存到">
        <div
          v-for="o in OPTIONS"
          :key="o.key"
          role="radio"
          tabindex="0"
          class="flex cursor-pointer items-center gap-2.5 rounded-[8px] px-2.5 py-2 outline-none focus-visible:ring-2 focus-visible:ring-ring/40"
          :class="dest === o.key ? 'bg-muted' : ''"
          :aria-checked="dest === o.key"
          data-testid="save-dest"
          :data-dest="o.key"
          :data-on="dest === o.key ? 'true' : undefined"
          @click="choose(o.key)"
          @keydown.enter.prevent="choose(o.key)"
          @keydown.space.prevent="choose(o.key)"
        >
          <span
            class="size-4 shrink-0 rounded-full"
            :class="dest === o.key ? 'bg-primary shadow-[inset_0_0_0_4.5px_var(--primary),inset_0_0_0_8px_#fff]' : 'shadow-[inset_0_0_0_1px_rgba(0,0,0,0.25)]'"
          />
          <div class="min-w-0 flex-1">
            <div>{{ o.label }}</div>
            <div v-if="o.detail" class="truncate text-xs text-muted-foreground" :title="o.detail" data-testid="save-dest-detail">{{ o.detail }}</div>
          </div>
          <Button
            v-if="o.pick"
            variant="outline"
            :disabled="picking"
            :data-testid="o.key === 'folder' ? 'save-pick-folder' : 'save-pick-dir'"
            @click.stop="pick(o.key)"
          >选择…</Button>
        </div>
      </div>

      <div class="flex flex-col gap-0.5 px-0.5 text-xs text-muted-foreground empty:hidden">
        <p v-if="nothing" data-testid="save-nothing-note">还没有操作</p>
        <p v-if="props.hasManual && (chosen?.count ?? 0) > 1" data-testid="save-manual-note">手画的框（裁剪、擦除、框选、照片框、章框）和手拖的角度只用于当前这一页</p>
        <p v-if="dest === 'inplace' && chosen?.rejected" data-testid="save-rejected-note">其中 {{ chosen.rejected }} 页已驳回，保存后回去再审</p>
      </div>

      <DialogFooter>
        <Button variant="outline" data-testid="save-cancel" @click="open = false">取消</Button>
        <Button :disabled="!canSave" data-testid="save-confirm" @click="submit()">
          <LoaderCircleIcon v-if="props.starting" class="animate-spin" />保存
        </Button>
      </DialogFooter>

      <FolderPicker
        v-model:open="pickerOpen"
        :root-id="props.project.root_folder_id"
        :root-name="props.project.project_name"
        :initial-folder-id="folder?.id ?? props.folderId"
        title="保存到文件夹"
        confirm-text="存到这里"
        @confirm="(f) => (folder = f)"
      >
        <template #footer-start="{ selected, refresh, select }">
          <Button variant="ghost" size="sm" data-testid="picker-new-folder" @click="askNewFolder(selected, { refresh, select })">+ 新建文件夹</Button>
          <NewFolderDialog v-model:open="newFolderOpen" :parent="newFolderParent" @created="onFolderCreated" />
        </template>
      </FolderPicker>
    </DialogContent>
  </Dialog>
</template>
