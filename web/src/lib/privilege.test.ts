import { describe, expect, it } from 'vitest'

import type { RoleItem } from '@/api/types'

import { assignRoleBlock, deleteRoleBlock, manageUserBlock, type Operator, roleMenuBlock } from './privilege'

const op = (isAdmin: boolean, ...menus: string[]): Operator => ({ isAdmin, menuCodes: new Set(menus) })
const role = (role_code: string, ...menu_codes: string[]) => ({ role_code, role_name: role_code, menu_codes })

describe('privilege', () => {
  const admin = op(true)
  const manager = op(false, 'system.users', 'files')
  const adminRole = role('admin', 'system.users')
  const sysRole = role('sys', 'system.users')
  const otherSysRole = role('sys2', 'system.roles')
  const plainRole = role('scan', 'files', 'scan')

  it.each([
    ['admin can manage anyone', admin, [adminRole, otherSysRole], false],
    ['cannot manage an admin', manager, [adminRole], true],
    ['cannot manage someone with a system menu I lack', manager, [otherSysRole], true],
    ['can manage someone whose system menus I have', manager, [sysRole, plainRole], false],
  ])('manageUserBlock: %s', (_name, o, roles, blocked) => {
    expect(manageUserBlock(o, roles) !== null).toBe(blocked)
  })

  it.each([
    ['admin grants admin', admin, adminRole, false, false],
    ['non-admin grants admin', manager, adminRole, false, true],
    ['non-admin revokes admin', manager, adminRole, true, true],
    ['new role with a system menu I lack', manager, otherSysRole, false, true],
    ['removing a role I lack menus for is fine', manager, otherSysRole, true, false],
    ['new role whose menus I have', manager, sysRole, false, false],
  ])('assignRoleBlock: %s', (_name, o, r, had, blocked) => {
    expect(assignRoleBlock(o, r, had) !== null).toBe(blocked)
  })

  it.each([
    [admin, 'system.users', false],
    [manager, 'system.users', true],
    [manager, 'files', false],
  ])('roleMenuBlock %#', (o, menu, blocked) => {
    expect(roleMenuBlock(o, menu) !== null).toBe(blocked)
  })

  it.each([
    ['builtin role, even for admin', admin, { ...plainRole, is_builtin: true }, true],
    ['role with system menu, non-admin', manager, { ...sysRole, is_builtin: false }, true],
    ['role with system menu, admin', admin, { ...sysRole, is_builtin: false }, false],
    ['plain role, non-admin', manager, { ...plainRole, is_builtin: false }, false],
  ])('deleteRoleBlock: %s', (_name, o, r, blocked) => {
    expect(deleteRoleBlock(o, r as RoleItem) !== null).toBe(blocked)
  })
})
