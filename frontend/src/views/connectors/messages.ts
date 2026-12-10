// The native catalog already translates every supported tool name and description.
const en = {
  title: 'Connectors', intro: 'Knowledge tools for external assistants.', manage: 'Manage access',
  all: 'Knowledge tools', configured: 'Configured', notConfigured: 'Not configured', filter: 'Filter tools',
  loading: 'Loading tools…', unavailable: 'The tool catalog could not be loaded.', retry: 'Retry',
  noTools: 'No knowledge tools in this catalog.', noConfigured: 'No knowledge tools are configured on an enabled endpoint.',
  unknown: 'Endpoint settings are unavailable.', scope: 'Configured scope', workspace: 'No library restriction configured',
  selected: 'Selected libraries', policy: 'Access rules',
  rules: 'Configured means an enabled endpoint lists the tool, not that a client has connected. Each endpoint has its own library scope. The native MCP service blocks external calls if this deployment contains a controlled library.',
}
type Copy = typeof en
export const messages: Record<string, Copy> = {
  'en-US': en,
  'zh-CN': {
    title:'连接器', intro:'供外部助手调用的知识库工具。', manage:'管理接入',
    all:'知识工具', configured:'已配置', notConfigured:'未配置', filter:'筛选工具',
    loading:'正在读取工具…', unavailable:'暂时无法读取工具目录。', retry:'重试',
    noTools:'当前目录没有知识工具。', noConfigured:'尚无启用的端点配置知识工具。',
    unknown:'暂时无法读取端点配置。', scope:'配置范围', workspace:'未限定具体知识库',
    selected:'指定的知识库', policy:'接入规则',
    rules:'“已配置”表示启用的端点列出了该工具，不代表客户端已连通。每个端点单独限定知识库范围。部署中存在受控库时，原生 MCP 服务会阻止外部调用。',
  },
  'zh-TW': {
    title:'連接器', intro:'供外部助理呼叫的知識庫工具。', manage:'管理存取',
    all:'知識工具', configured:'已設定', notConfigured:'未設定', filter:'篩選工具',
    loading:'正在讀取工具…', unavailable:'暫時無法讀取工具目錄。', retry:'重試',
    noTools:'目前目錄沒有知識工具。', noConfigured:'尚無啟用的端點設定知識工具。',
    unknown:'暫時無法讀取端點設定。', scope:'設定範圍', workspace:'未限定特定知識庫',
    selected:'指定的知識庫', policy:'存取規則',
    rules:'「已設定」指啟用的端點列出了該工具，不代表用戶端已連線。每個端點分別限定知識庫範圍。部署中有受控知識庫時，原生 MCP 服務會阻止外部呼叫。',
  },
  'ja-JP': {
    title:'コネクター', intro:'外部アシスタント向けのナレッジツール。', manage:'アクセスを管理',
    all:'ナレッジツール', configured:'設定済み', notConfigured:'未設定', filter:'ツールを絞り込む',
    loading:'ツールを読み込み中…', unavailable:'ツール一覧を読み込めません。', retry:'再試行',
    noTools:'ナレッジツールはありません。', noConfigured:'有効なエンドポイントに設定されたツールはありません。',
    unknown:'エンドポイント設定を確認できません。', scope:'設定範囲', workspace:'対象ライブラリの指定なし',
    selected:'指定したライブラリ', policy:'アクセスのルール',
    rules:'設定済みは有効なエンドポイントの設定を示し、接続確認ではありません。対象ライブラリはエンドポイントごとに異なります。管理対象ライブラリがある環境では、標準の MCP サービスが外部呼び出しを拒否します。',
  },
  'ko-KR': {
    title:'커넥터', intro:'외부 어시스턴트가 호출하는 지식 도구입니다.', manage:'접근 관리',
    all:'지식 도구', configured:'설정됨', notConfigured:'설정되지 않음', filter:'도구 필터',
    loading:'도구 불러오는 중…', unavailable:'도구 목록을 불러올 수 없습니다.', retry:'다시 시도',
    noTools:'지식 도구가 없습니다.', noConfigured:'활성 엔드포인트에 설정된 지식 도구가 없습니다.',
    unknown:'엔드포인트 설정을 확인할 수 없습니다.', scope:'설정 범위', workspace:'지식 베이스 범위 미지정',
    selected:'선택한 지식 베이스', policy:'접근 규칙',
    rules:'설정됨은 활성 엔드포인트에 도구가 등록된 상태이며 연결 성공 여부를 나타내지 않습니다. 지식 범위는 엔드포인트마다 다릅니다. 배포 환경에 통제된 지식 베이스가 있으면 기본 MCP 서비스가 외부 호출을 차단합니다.',
  },
  'ru-RU': {
    title:'Коннекторы', intro:'Инструменты базы знаний для внешних ассистентов.', manage:'Настроить доступ',
    all:'Инструменты', configured:'Настроено', notConfigured:'Не настроено', filter:'Фильтр инструментов',
    loading:'Загрузка инструментов…', unavailable:'Не удалось загрузить каталог.', retry:'Повторить',
    noTools:'В каталоге нет инструментов базы знаний.', noConfigured:'На активных точках доступа инструменты не настроены.',
    unknown:'Не удалось получить настройки точек доступа.', scope:'Область настройки', workspace:'Без ограничения по базе знаний',
    selected:'Выбранные базы знаний', policy:'Правила доступа',
    rules:'Настройка активной точки доступа не подтверждает подключение клиента. Для каждой точки задаются свои базы знаний. Если в развёртывании есть контролируемая база, штатный сервис MCP блокирует внешние вызовы.',
  },
}
