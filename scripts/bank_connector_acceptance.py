"""Black-box MCP acceptance hook for bank_browser_acceptance.py's isolated loopback fixture.
No credentials are logged. Only a synthetic per-library sharing rule and one ready file/chunk
are seeded; actual login, app grants, calls, revocation and document mutations use native HTTP.
"""
import json
from http.client import HTTPConnection
from pathlib import Path
import sqlite3
from urllib.parse import urlsplit
from uuid import UUID, uuid4


def run(origin, db_path, admin, employee, kb, published, draft, personal):
    target = urlsplit(origin)
    db_path = Path(db_path).resolve()
    if (target.scheme != "http" or target.hostname != "127.0.0.1" or not target.port or
            target.path or target.username or target.password or target.query or target.fragment or
            db_path.name != "synthetic-bank.sqlite" or not db_path.parent.name.startswith("kxz-browser-")):
        raise ValueError("requires isolated synthetic bank browser fixture")
    for value in (kb, published, draft, personal):
        assert str(UUID(value)) == value
    checks = []
    def check(label, good):
        if not good:
            raise AssertionError(label)
        checks.append(label)

    def http(method, path, token, data=None, expected=200):
        assert path.startswith(("/api/v1/", "/bank-mcp/")) and "?" not in path
        c = HTTPConnection(target.hostname, target.port, timeout=20)
        try:
            c.request(method, path, json.dumps(data).encode() if data is not None else None, {
                "Authorization": "Bearer " + token, "Content-Type": "application/json",
                "Accept": "application/json, text/event-stream"})
            response = c.getresponse()
            raw = response.read(512_000).decode()
            assert response.status == expected, f"{method} {path.split('/')[1]}: expected {expected}, got {response.status}"
            if response.status != 200 and response.status != 201:
                return None
            if raw.lstrip().startswith(("event:", "data:")):
                raw = next(line[5:].strip() for line in raw.splitlines() if line.startswith("data:"))
            return json.loads(raw)
        finally:
            c.close()

    api = "/api/v1/bank/connector-grants"
    roster = f"/api/v1/bank/access/enrolled-libraries/{kb}/readers"
    with sqlite3.connect(db_path) as conn:
        who = conn.execute("SELECT id FROM users WHERE username='DemoReader'").fetchone()
    assert who, "missing synthetic registered reader"
    def set_reader(on):
        r = http("GET", roster, admin)["data"]
        http("PUT", roster, admin, {"user_id": who[0], "assigned": on, "revision": r["revision"]})
    def issue(target_kb, kind, names, status=201):
        response = http("POST", api, employee,
                        {"app_name":"演练客户端","kb_id":target_kb,"scope_kind":kind,"tools":names},status)
        if status != 201:
            return None
        issued = response["data"]
        assert issued["path"] == "/bank-mcp/" + issued["grant"]["id"]
        return issued
    def rpc(grant, method, params, expected=200):
        return http("POST", grant["path"], grant["token"], {"jsonrpc":"2.0","id":1,"method":method,"params":params}, expected)
    def call(grant, tool, args=None, failed=False):
        r = rpc(grant,"tools/call",{"name":tool,"arguments":args or {}})
        if failed:
            assert "error" in r or r.get("result",{}).get("isError")
            return
        result = r["result"]
        assert not result.get("isError"), tool
        return result["structuredContent"]["data"]

    department_tools = ["list_published_documents","search_published","read_published_excerpt"]
    set_reader(True)
    check("Assigned reader without Share cannot issue a department app grant",
          not http("GET",api+"/eligible-libraries",employee)["data"] and issue(kb,"published",department_tools,404) is None)
    with sqlite3.connect(db_path) as conn:
        tenant = conn.execute("SELECT tenant_id FROM knowledge_bases WHERE id=?", (kb,)).fetchone()[0]
        revision, raw = conn.execute("SELECT revision,policy_json FROM bank_access_policies WHERE tenant_id=?", (tenant,)).fetchone()
        policy = json.loads(raw); lib = policy["libraries"][kb]
        lib.setdefault("rules",[]).append({"action":"share","effect":"allow","subject":{"kind":"department","id":lib["department"]}})
        assert conn.execute("UPDATE bank_access_policies SET revision=revision+1,policy_json=? WHERE tenant_id=? AND revision=?",
                            (json.dumps(policy),tenant,revision)).rowcount == 1
    check("Explicit synthetic Share + actual direct assignment exposes only the permitted governed library",
          [x["kb_id"] for x in http("GET",api+"/eligible-libraries",employee)["data"]] == [kb])
    gov = issue(kb,"published",department_tools)
    init = rpc(gov,"initialize",{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"loopback-qa","version":"1"}})
    check("Native MCP initializes and lists exactly the three approved published tools",
          "serverInfo" in init["result"] and {x["name"] for x in rpc(gov,"tools/list",{})["result"]["tools"]}==set(department_tools))
    docs = call(gov,"list_published_documents"); hits=call(gov,"search_published",{"query":"双人复核"})
    check("Governed metadata and keyword result exclude the draft", [x["document_id"] for x in docs]==[published] and [x["document_id"] for x in hits]==[published])
    pin = {"document_id":published,"page":1,"publication_version":docs[0]["publication_version"],"policy_version":docs[0]["policy_version"]}
    page = call(gov,"read_published_excerpt",pin)
    check("Pinned governed read returns derived text, never original/workflow content",
          page["representation"]=="derived_text" and "双人复核" in page["text"] and "未发布来源原件" not in str(page))
    call(gov,"read_published_excerpt",dict(pin,document_id=draft),failed=True)
    call(gov,"read_document",{"document_id":published},failed=True)
    call(gov,"delete_document",{"document_id":published,"expected_revision":1},failed=True)
    check("Protected draft, original-path tool and writes are refused",True)
    set_reader(False);rpc(gov,"tools/list",{},401);set_reader(True);rpc(gov,"tools/list",{},401);set_reader(False)
    check("Revocation is immediate and later reassigning the reader does not revive the old credential",True)

    personal_tools=["list_knowledge_bases","list_documents","grep_chunks","read_document","add_document","update_document","delete_document"]
    g=issue(personal,"personal",personal_tools)
    check("Personal connection lists exactly seven tools and one owned library",
          {x["name"] for x in rpc(g,"tools/list",{})["result"]["tools"]}==set(personal_tools) and [x["kb_id"] for x in call(g,"list_knowledge_bases")]==[personal])
    example=str(uuid4())
    with sqlite3.connect(db_path) as conn:
        home=conn.execute("SELECT tenant_id FROM knowledge_bases WHERE id=? AND creator_id=?", (personal,who[0])).fetchone()[0]
        conn.execute("INSERT INTO knowledges(id,tenant_id,knowledge_base_id,title,parse_status,enable_status,type,source,channel) VALUES(?,?,?,'模拟资料','completed','enabled','file','file','web')",(example,home,personal))
        conn.execute("INSERT INTO chunks(id,knowledge_id,tenant_id,knowledge_base_id,content,chunk_index,content_revision,is_enabled,index_status,chunk_type,start_at,end_at) VALUES(?,?,?,?,'回单示例',0,1,1,'ready','text',0,4)",(str(uuid4()),example,home,personal))
    check("Ordinary list, literal search and read return the approved ready excerpt",
          [x["document_id"] for x in call(g,"list_documents")]==[example] and
          call(g,"grep_chunks",{"query":"回单"})[0]["document_id"]==example and
          call(g,"read_document",{"document_id":example})[0]["text"]=="回单示例")
    new=call(g,"add_document",{"title":"模拟草稿","content":"本连接的合成草稿。"})
    edited=call(g,"update_document",{"document_id":new["document_id"],"expected_revision":new["revision"],"title":"更新草稿","content":"仅修改自己的测试草稿。"})
    check("Native app creates and updates its own ordinary unpublished draft", new["status"]=="draft" and edited["revision"]==2)
    call(g,"delete_document",{"document_id":example,"expected_revision":1},failed=True)
    discarded=call(g,"delete_document",{"document_id":new["document_id"],"expected_revision":edited["revision"]})
    check("Native app can discard its own draft but not the ready file",discarded["status"]=="deleted")
    http("DELETE",api+"/"+g["grant"]["id"],employee);rpc(g,"tools/list",{},401)
    check("Revoked personal bearer cannot list or use any tools",True)
    return checks
