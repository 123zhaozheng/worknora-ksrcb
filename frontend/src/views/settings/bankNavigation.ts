// Settings sections of the bank build. Labels are i18n keys (bankAdmin.settings.*);
// every administrative section is hidden unless the signed-in user is a verified system admin.
export type BankSettingsGroup = 'account' | 'system' | 'platform'
const account = { key: 'userprofile', labelKey: 'bankAdmin.settings.navAccount', icon: 'user', group: 'account' } as const
const administrative = [
  { key: 'bank-registration', labelKey: 'bankAdmin.settings.navRegistration', icon: 'user-checked', group: 'system' },
  { key: 'bank-departments', labelKey: 'bankAdmin.settings.navDepartments', icon: 'usergroup', group: 'system' },
  { key: 'bank-members', labelKey: 'bankAdmin.settings.navMembers', icon: 'user-setting', group: 'system' },
  { key: 'bank-governance', labelKey: 'bankAdmin.settings.navGovernance', icon: 'task-checked', group: 'system' },
  { key: 'system-audit-log', labelKey: 'bankAdmin.settings.navAudit', icon: 'history', group: 'system' },
  { key: 'models', labelKey: 'bankAdmin.settings.navModels', icon: 'control-platform', group: 'platform' },
  { key: 'retrieval', labelKey: 'bankAdmin.settings.navRetrieval', icon: 'search', group: 'platform' },
  { key: 'parser', labelKey: 'bankAdmin.settings.navParser', icon: 'file-search', group: 'platform' },
] as const
export type BankSettingsKey = typeof account.key | (typeof administrative)[number]['key']
export const BANK_GROUP_LABEL: Record<BankSettingsGroup, string> = {
  account: 'bankAdmin.settings.groupAccount',
  system: 'bankAdmin.settings.groupSystem',
  platform: 'bankAdmin.settings.groupPlatform',
}
export function bankSections(systemAdmin: boolean) {
  return systemAdmin ? [account, ...administrative] : [account]
}
export function bankSection(requested: unknown, systemAdmin: boolean): BankSettingsKey {
  return bankSections(systemAdmin).find(item => item.key === requested)?.key ?? account.key
}
