<script setup lang="ts">
// 登录后的外框：左侧导航 + 右侧页面（M17 按 requirements 5.13"外壳"改）。
// 导航完全由 /api/me/menus 生成：
// - 业务界面：非 system.* 的菜单，按 lib/menu-icons.ts 的分组排（工作台；处理；归档）；"审核""审核分配"后面带
//   待审数、待分配数（composables/useNavCounts.ts）；有任意 system.* 菜单时，下面显示"系统管理"入口。
// - /system 下：侧栏换成 system.* 菜单，顶部提供"← 返回业务界面"。
// - 侧栏底部：项目切换器（业务界面）、当前用户、设置（只在客户端里）、退出。
// 侧栏能收起（M7-11）：收起是一条窄栏，只有菜单图标（悬停提示名字），项目切换器只显示项目编码，用户区只剩头像
// （点开是用户菜单）；顶部的按钮或 ⌘B / Ctrl+B 切换，按本机记住（composables/useSidebarCollapse.ts）。
// 用户区的"设置"（M7-11，只在客户端里）：客户端的设置页 /settings，取代原来的"关于""本机图片缓存"两个对话框。
import {
  ArrowLeftIcon,
  LogOutIcon,
  MonitorCogIcon,
  PanelLeftCloseIcon,
  PanelLeftOpenIcon,
  SettingsIcon,
} from '@lucide/vue'
import { computed, onBeforeUnmount, ref, watchEffect } from 'vue'
import { RouterView, useRoute, useRouter } from 'vue-router'

import ProjectSwitcher from '@/components/app/ProjectSwitcher.vue'
import SideNavLink from '@/components/app/SideNavLink.vue'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useLogout } from '@/composables/useLogout'
import { useNavCounts } from '@/composables/useNavCounts'
import { SIDEBAR_SHORTCUT, useSidebarCollapse } from '@/composables/useSidebarCollapse'
import { SETTINGS_PATH } from '@/composables/useTraySettings'
import { groupMenus, menuIcon, menuName } from '@/lib/menu-icons'
import { useSessionStore } from '@/stores/session'
import { useShellStore } from '@/stores/shell'
// M1-13：托盘菜单"继续热文件夹"失败时（tray:error），在任何页面都弹出原因（只在壳里订阅）。
import { useTrayErrors } from '@/composables/useTrayErrors'
// M7-1：许可证提醒条（只给管理员）。
import LicenseBanner from '@/components/app/LicenseBanner.vue'

const session = useSessionStore()
const shell = useShellStore()
const route = useRoute()
const router = useRouter()

const inSystem = computed(() => route.path === '/system' || route.path.startsWith('/system/'))
/** 侧栏的菜单：业务界面按组，系统管理是一组（没有标题）。 */
const groups = computed(() =>
  inSystem.value ? [{ title: null, items: session.systemMenus }] : groupMenus(session.businessMenus),
)
const empty = computed(() => groups.value.every((g) => g.items.length === 0))
const { counts } = useNavCounts()
const activeCode = computed(() => session.menuForPath(route.path)?.menu_code)
const roleNames = computed(() => session.me?.roles.map((r) => r.role_name).join(' · ') || '没有角色')
const initial = computed(() => (session.me?.display_name || session.me?.username || '?').slice(0, 1))

const { collapsed, toggle } = useSidebarCollapse({ shortcut: true })
function expand() {
  collapsed.value = false
}
// 对话框（从工具栏落下的面板）、确认框相对右边的内容区居中：把侧栏的宽度告诉它们（components/ui/dialog）。
watchEffect(() => {
  document.documentElement.style.setProperty('--shell-inset', collapsed.value ? '56px' : '196px')
})
onBeforeUnmount(() => document.documentElement.style.removeProperty('--shell-inset'))
const toggleLabel = computed(() => `${collapsed.value ? '展开' : '收起'}侧栏（${SIDEBAR_SHORTCUT}）`)

const { loggingOut, logout } = useLogout()

/** 客户端的设置页只在客户端里有。 */
const hasSettings = computed(() => shell.inShell)
const onSettings = computed(() => route.path === SETTINGS_PATH)
const userMenuOpen = ref(false)

function openSettings() {
  userMenuOpen.value = false
  void router.push(SETTINGS_PATH)
}

function logoutFromMenu() {
  userMenuOpen.value = false
  void logout()
}

// M1-13：托盘的出错提示。
useTrayErrors()
</script>

<template>
  <div class="flex h-screen min-h-0 bg-background">
    <aside
      class="flex shrink-0 flex-col overflow-x-hidden border-r border-sidebar-border bg-sidebar pt-2.5 pb-2 text-sidebar-foreground transition-[width] duration-200"
      :class="collapsed ? 'w-14 px-2' : 'w-[196px] px-2.5'"
      data-testid="side-nav"
      :data-collapsed="collapsed ? 'true' : 'false'"
    >
      <div class="mb-1.5 flex h-7 shrink-0 items-center" :class="collapsed ? 'justify-center' : 'pr-0.5 pl-2'">
        <span v-if="!collapsed" class="min-w-0 flex-1 truncate text-sm font-semibold text-foreground">
          {{ inSystem ? '系统管理' : 'Doclite' }}
        </span>
        <Tooltip>
          <TooltipTrigger as-child>
            <button
              type="button"
              class="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-fill hover:text-foreground"
              :aria-label="toggleLabel"
              data-testid="sidebar-toggle"
              @click="toggle"
            >
              <PanelLeftOpenIcon v-if="collapsed" class="size-4" :stroke-width="1.6" />
              <PanelLeftCloseIcon v-else class="size-4" :stroke-width="1.6" />
            </button>
          </TooltipTrigger>
          <TooltipContent side="right" :side-offset="8">{{ toggleLabel }}</TooltipContent>
        </Tooltip>
      </div>

      <SideNavLink
        v-if="inSystem && session.businessHome"
        :to="session.businessHome"
        :icon="ArrowLeftIcon"
        label="返回业务界面"
        :collapsed="collapsed"
        class="mb-1"
        data-testid="nav-back"
      />

      <nav class="flex min-h-0 flex-col gap-px overflow-y-auto">
        <template v-for="(g, gi) in groups" :key="gi">
          <template v-if="g.title">
            <div v-if="collapsed" class="mx-2 my-1.5 h-px shrink-0 bg-sidebar-border" />
            <div v-else class="px-2 pt-2.5 pb-1 text-2xs font-semibold text-faint">{{ g.title }}</div>
          </template>
          <SideNavLink
            v-for="m in g.items"
            :key="m.menu_code"
            :to="m.route_path!"
            :icon="menuIcon(m.menu_code)"
            :label="menuName(m)"
            :count="inSystem ? null : counts[m.menu_code]"
            :collapsed="collapsed"
            :active="activeCode === m.menu_code"
            :data-menu="m.menu_code"
            :data-active="activeCode === m.menu_code ? 'true' : undefined"
          />
        </template>
        <p v-if="empty && !collapsed" class="px-2 py-2 text-xs text-muted-foreground">没有可用的菜单</p>
      </nav>

      <div class="min-h-2 flex-1" />

      <SideNavLink
        v-if="!inSystem && session.hasSystem"
        to="/system"
        :icon="SettingsIcon"
        label="系统管理"
        :collapsed="collapsed"
        class="mb-2 shrink-0"
        data-testid="nav-system"
      />

      <!-- 底部：项目切换器（M1-5，当前项目在 stores/project.ts；没有业务菜单的用户不显示）和当前用户。
           展开时用户一行是姓名和角色、设置（只在客户端里）、退出；收起时只有头像，点开是用户菜单。 -->
      <div class="flex shrink-0 flex-col gap-1 border-t border-sidebar-border pt-2">
        <ProjectSwitcher
          v-if="!inSystem && session.businessMenus.length > 0"
          :collapsed="collapsed"
          @expand="expand"
        />
        <div v-if="!collapsed" class="flex h-7 items-center gap-0.5 pl-2" data-testid="user-area">
          <div class="min-w-0 flex-1 truncate text-xs text-muted-foreground" :title="roleNames">
            <span class="text-foreground">{{ session.me?.display_name }}</span>
            <span class="text-faint"> · </span>{{ roleNames }}
          </div>
          <button
            v-if="hasSettings"
            type="button"
            class="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-fill hover:text-foreground"
            :class="onSettings ? 'bg-sidebar-accent text-foreground' : ''"
            title="设置（服务器、本机存储、版本）"
            data-testid="open-settings"
            @click="openSettings"
          >
            <MonitorCogIcon class="size-4" :stroke-width="1.6" />
          </button>
          <button
            type="button"
            class="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-fill hover:text-foreground"
            title="退出登录"
            data-testid="logout"
            :disabled="loggingOut"
            @click="logout"
          >
            <LogOutIcon class="size-4" :stroke-width="1.6" />
          </button>
        </div>
        <div v-else class="flex justify-center" data-testid="user-area">
          <Popover v-model:open="userMenuOpen">
            <PopoverTrigger as-child>
              <button
                type="button"
                class="flex size-7 items-center justify-center rounded-full bg-fill-strong text-xs font-medium text-foreground hover:bg-black/12"
                :class="onSettings ? 'ring-2 ring-primary/40' : ''"
                :aria-label="`${session.me?.display_name ?? ''}的菜单`"
                data-testid="user-menu"
              >{{ initial }}</button>
            </PopoverTrigger>
            <PopoverContent side="right" align="end" :side-offset="10" class="w-52 gap-0 p-1.5" data-testid="user-menu-content">
              <div class="mb-1 border-b px-2.5 pt-1 pb-2">
                <div class="truncate text-sm font-medium text-foreground">{{ session.me?.display_name }}</div>
                <div class="truncate text-xs text-muted-foreground">{{ roleNames }}</div>
              </div>
              <button
                v-if="hasSettings"
                type="button"
                class="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm text-foreground hover:bg-fill"
                data-testid="open-settings"
                @click="openSettings"
              >
                <MonitorCogIcon class="size-4 text-muted-foreground" :stroke-width="1.6" />设置
              </button>
              <button
                type="button"
                class="flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm text-foreground hover:bg-fill"
                data-testid="logout"
                :disabled="loggingOut"
                @click="logoutFromMenu"
              >
                <LogOutIcon class="size-4 text-muted-foreground" :stroke-width="1.6" />退出登录
              </button>
            </PopoverContent>
          </Popover>
        </div>
      </div>
    </aside>

    <main id="page-main" class="relative flex min-w-0 flex-1 flex-col overflow-hidden">
      <LicenseBanner />
      <RouterView />
    </main>
  </div>
</template>
