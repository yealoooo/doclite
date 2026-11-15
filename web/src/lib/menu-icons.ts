// 侧栏菜单的图标、名字和分组（M7-11；M17 按 requirements 5.13 改）。菜单来自 /api/me/menus，没有图标、分组字段，
// 这里按菜单码配。不认识的菜单用一个圆点，排在最后、不分组。

import {
  CircleCheckIcon,
  CircleIcon,
  DatabaseIcon,
  DownloadIcon,
  FolderIcon,
  FolderKanbanIcon,
  HouseIcon,
  KeyRoundIcon,
  PackageIcon,
  ScrollTextIcon,
  ShieldCheckIcon,
  SlidersHorizontalIcon,
  UploadIcon,
  UserRoundCheckIcon,
  UsersIcon,
} from '@lucide/vue'
import type { Component } from 'vue'

const ICONS: Record<string, Component> = {
  dashboard: HouseIcon,
  scan: UploadIcon,
  files: FolderIcon,
  image: SlidersHorizontalIcon,
  review_assign: UserRoundCheckIcon,
  review: CircleCheckIcon,
  catalog: PackageIcon,
  export: DownloadIcon,
  'system.users': UsersIcon,
  'system.roles': ShieldCheckIcon,
  'system.projects': FolderKanbanIcon,
  'system.storage': DatabaseIcon,
  'system.license': KeyRoundIcon,
  'system.audit': ScrollTextIcon,
}

export function menuIcon(menuCode: string): Component {
  return ICONS[menuCode] ?? CircleIcon
}

/** 界面上的叫法和库里的 menu_name 不一样的菜单（5.13：工作台、审核）。server 和库里的名字不动。 */
const NAMES: Record<string, string> = {
  dashboard: '工作台',
  review: '审核',
}

/** 菜单在界面上的名字（侧栏、页面标题、角色的菜单树、窗口标题都用它）。 */
export function menuName(menu: { menu_code: string; menu_name: string }): string {
  return NAMES[menu.menu_code] ?? menu.menu_name
}

/** 业务菜单在侧栏里的分组和顺序（5.13"外壳"）：第一组没有标题。 */
const GROUPS: { title: string | null; codes: string[] }[] = [
  { title: null, codes: ['dashboard'] },
  { title: '处理', codes: ['scan', 'files', 'image', 'review_assign', 'review'] },
  { title: '归档', codes: ['catalog', 'export'] },
]

export interface MenuGroup<M> {
  title: string | null
  items: M[]
}

/** 把业务菜单按上面的分组排好；空的组不要，不认识的菜单按原来的顺序放在最后一组（没有标题）。 */
export function groupMenus<M extends { menu_code: string }>(menus: readonly M[]): MenuGroup<M>[] {
  const byCode = new Map(menus.map((m) => [m.menu_code, m]))
  const used = new Set<string>()
  const out: MenuGroup<M>[] = []
  for (const g of GROUPS) {
    const items = g.codes.flatMap((c) => byCode.get(c) ?? [])
    for (const m of items) used.add(m.menu_code)
    if (items.length) out.push({ title: g.title, items })
  }
  const rest = menus.filter((m) => !used.has(m.menu_code))
  if (rest.length) out.push({ title: null, items: rest })
  return out
}
