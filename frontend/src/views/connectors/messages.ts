// Connector page copy (bank edition ships Simplified Chinese only).
export const copy = {
  title:'连接器', intro:'供外部助手调用的知识库工具。', manage:'管理接入',
  all:'知识工具', configured:'已配置', notConfigured:'未配置', filter:'筛选工具',
  loading:'正在读取工具…', unavailable:'暂时无法读取工具目录。', retry:'重试',
  noTools:'当前目录没有知识工具。', noConfigured:'尚无启用的端点配置知识工具。',
  unknown:'暂时无法读取端点配置。', scope:'配置范围', workspace:'未限定具体知识库',
  selected:'指定的知识库', policy:'接入规则',
  rules:'“已配置”表示启用的端点列出了该工具，不代表客户端已连通。每个端点单独限定知识库范围。部署中存在受控库时，原生 MCP 服务会阻止外部调用。',
}

export type ConnectorCopy = typeof copy
