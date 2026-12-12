// Shared vocabulary for the knowledge-space and sharing model.
export default {
  bankSpace: {
    space: { personal: '个人知识库', department: '部门知识库', plaza: '共享知识广场' },
    level: { search_only: '仅检索', read: '可阅读', download: '可下载', edit: '可编辑', manage: '管理' },
    levelHint: {
      search_only: '问答时可引用内容，不能预览原文',
      read: '可在线预览原文，不能下载',
      download: '可预览并下载原文件',
      edit: '可上传、修改和删除文档',
      manage: '可管理共享与授权',
    },
    shareState: {
      private: '私有',
      granted: '已授权 {count} 人/组',
      departmentPending: '部门审批中',
      departmentShared: '已共享到部门',
      plazaPending: '广场审核中',
      plazaPublished: '已发布到广场',
    },
    subject: { user: '成员', group: '用户组', department: '部门', plaza: '知识广场' },
    status: { pending: '待审批', approved: '已通过', rejected: '已驳回', withdrawn: '已撤回' },
    kind: { registration: '注册申请', department_share: '部门共享', plaza_publish: '广场发布' },
    approver: { department_admin: '部门管理员', system_admin: '系统管理员' },
    watermark: '预览加水印',
    reshare: '允许再次共享',
    searchOnlyBlocked: '仅检索权限，无法查看原文',
  },
}
