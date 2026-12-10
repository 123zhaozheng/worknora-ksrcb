import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const zh = {
  workspace:'部门工作台', admin:'部门管理员', employee:'部门成员', manage:'部门知识库', access:'我可使用的库',
  unavailable:'无法加载部门工作台', denied:'你当前没有部门工作台的访问权限。', retry:'重试', loading:'正在加载…',
  local:'本部门', cross:'跨部门授权', other:'其他授权', open:'打开知识库',
  noAccess:'暂无获授权的知识库', noLibraries:'部门还没有知识库', noMatch:'没有匹配的知识库',
  search:'查找知识库', create:'新建知识库', rename:'改名', readers:'查阅授权', name:'知识库名称',
  cancel:'取消', save:'保存', close:'关闭', createNote:'新建后，请为需要查阅的同事分配权限。',
  select:'选择成员', member:'部门成员', grant:'授予查阅', revoke:'撤销查阅',
  assigned:'已直接授权', unassigned:'未直接授权', noMembers:'没有其他可分配权限的部门成员。',
  accessNote:'这里只管理直接授权。资料密级和其他授权仍然有效。',
  conflict:'资料已更新，请刷新后重新操作。', refresh:'刷新', failed:'操作未确认，请刷新后再试。',
  created:'部门知识库已创建。', renamed:'知识库名称已更新。', granted:'已授予该成员查阅权限。', revoked:'已撤销该成员的直接授权。',
  canRead:'目录', canAuthor:'投稿', canReview:'复核', nameLimit:'请输入有效的知识库名称。',
}
const en: typeof zh = {
  workspace:'Department workspace', admin:'Department admin', employee:'Department member', manage:'Department libraries', access:'My library access',
  unavailable:'Cannot load the department workspace', denied:'You do not have access to this workspace.', retry:'Retry', loading:'Loading…',
  local:'My department', cross:'Cross-department access', other:'Other grants', open:'Open library',
  noAccess:'No libraries have been granted to you', noLibraries:'No department libraries yet', noMatch:'No matching libraries',
  search:'Find a library', create:'New library', rename:'Rename', readers:'Reader access', name:'Library name',
  cancel:'Cancel', save:'Save', close:'Close', createNote:'After creating the library, grant access to the colleagues who need it.',
  select:'Select a member', member:'Department member', grant:'Grant access', revoke:'Revoke access',
  assigned:'Direct grant', unassigned:'No direct grant', noMembers:'No other department members can be assigned.',
  accessNote:'Only direct grants are managed here. Document classification and other grants still apply.',
  conflict:'This information changed. Refresh and try again.', refresh:'Refresh', failed:'The change was not confirmed. Refresh before retrying.',
  created:'Department library created.', renamed:'Library name updated.', granted:'Reader access granted.', revoked:'Direct reader grant revoked.',
  canRead:'Catalog', canAuthor:'Author', canReview:'Review', nameLimit:'Enter a valid library name.',
}
export function useDepartmentLabels() {
  const { locale } = useI18n()
  return computed(() => locale.value.startsWith('zh') ? zh : en)
}
