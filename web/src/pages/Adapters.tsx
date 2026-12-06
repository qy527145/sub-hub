import { useCallback, useEffect, useState } from "react";
import {
  Braces,
  CheckCircle2,
  Code2,
  ExternalLink,
  FlaskConical,
  Pencil,
  Plus,
  Sparkles,
  Trash2,
} from "lucide-react";
import { api } from "../lib/api";
import type { Adapter, ProxyNode } from "../lib/types";
import {
  Badge,
  EmptyState,
  ErrorBanner,
  Field,
  LoadingBlock,
  Modal,
  PageHeader,
  Toggle,
  useConfirm,
} from "../components/ui";
import { formatDateTime } from "../lib/format";
import { useToast } from "../context/ToastContext";

const SAMPLE_SCRIPT = `// SubHub 运行时适配器：把任意格式转成节点数组
// ctx.body       原始响应文本
// ctx.contentType / ctx.url / ctx.headers
// 内置函数：b64decode(s), b64encode(s), lines(s), console.log(...)

function parse(ctx) {
  const data = JSON.parse(ctx.body);

  // 非标准格式在这里做映射即可
  return (data.proxy_list || []).map((p) => ({
    type: p.kind,             // ss / vmess / vless / trojan / hysteria2 ...
    name: p.remark,
    server: p.host,
    port: Number(p.port),
    cipher: p.method,         // ss 加密方式
    password: p.secret,       // ss/trojan/hysteria2 密码
    uuid: p.uuid,             // vmess/vless/tuic
    network: p.network,       // ws / grpc / h2
    tls: Boolean(p.tls),
    sni: p.sni,
    path: p.path,
    host: p.host_header,
  }));
}
`;

const SAMPLE_BODY = `{
  "proxy_list": [
    {
      "remark": "HK-01",
      "kind": "ss",
      "host": "203.0.113.10",
      "port": 443,
      "secret": "demo-password",
      "method": "aes-128-gcm"
    },
    {
      "remark": "JP-01",
      "kind": "vmess",
      "host": "198.51.100.20",
      "port": 443,
      "uuid": "11111111-2222-3333-4444-555555555555",
      "network": "ws",
      "tls": true,
      "sni": "example.com",
      "path": "/ray"
    }
  ]
}`;

interface FormState {
  id?: number;
  name: string;
  slug: string;
  description: string;
  script: string;
  enabled: boolean;
}

const emptyForm: FormState = {
  name: "",
  slug: "",
  description: "",
  script: SAMPLE_SCRIPT,
  enabled: true,
};

export function AdaptersPage() {
  const [items, setItems] = useState<Adapter[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const [form, setForm] = useState<FormState>(emptyForm);
  const [saving, setSaving] = useState(false);
  const [testBody, setTestBody] = useState(SAMPLE_BODY);
  const [testing, setTesting] = useState(false);
  const [testError, setTestError] = useState("");
  const [testNodes, setTestNodes] = useState<ProxyNode[] | null>(null);
  const toast = useToast();
  const confirm = useConfirm();

  const load = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const result = await api.get<{ items: Adapter[] }>("/adapters");
      setItems(result.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const openCreate = () => {
    setForm({ ...emptyForm });
    setTestBody(SAMPLE_BODY);
    setTestNodes(null);
    setTestError("");
    setOpen(true);
  };

  const openEdit = (a: Adapter) => {
    setForm({ ...a });
    setTestBody(SAMPLE_BODY);
    setTestNodes(null);
    setTestError("");
    setOpen(true);
  };

  const set = <K extends keyof FormState>(key: K, value: FormState[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const save = async () => {
    if (!form.name.trim()) {
      toast.error("请填写适配器名称");
      return;
    }
    if (!form.script.trim()) {
      toast.error("脚本不能为空");
      return;
    }
    setSaving(true);
    try {
      const payload = {
        name: form.name.trim(),
        slug: form.slug.trim(),
        description: form.description,
        script: form.script,
        enabled: form.enabled,
      };
      if (form.id) {
        await api.put(`/adapters/${form.id}`, payload);
        toast.success("适配器已更新");
      } else {
        await api.post("/adapters", payload);
        toast.success("适配器已创建");
      }
      setOpen(false);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "保存失败");
    } finally {
      setSaving(false);
    }
  };

  const test = async () => {
    if (!form.script.trim()) {
      setTestError("脚本为空");
      return;
    }
    if (!testBody.trim()) {
      setTestError("请提供测试内容");
      return;
    }
    setTesting(true);
    setTestError("");
    setTestNodes(null);
    try {
      const result = await api.post<{ nodes: ProxyNode[]; count: number }>("/adapters/test", {
        script: form.script,
        body: testBody,
        content_type: "application/json",
      });
      setTestNodes(result.nodes);
      toast.success(`解析成功 · ${result.count} 个节点`);
    } catch (err) {
      setTestError(err instanceof Error ? err.message : "测试失败");
    } finally {
      setTesting(false);
    }
  };

  const remove = async (a: Adapter) => {
    if (
      !(await confirm({
        title: "删除适配器？",
        message: `将删除「${a.name}」。引用它的上游会回退到自动识别格式。`,
        confirmLabel: "删除",
        danger: true,
      }))
    )
      return;
    try {
      await api.del(`/adapters/${a.id}`);
      toast.success("已删除");
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "删除失败");
    }
  };

  if (loading && items.length === 0) {
    return (
      <>
        <PageHeader title="格式适配器" />
        <LoadingBlock label="正在加载适配器…" />
      </>
    );
  }

  return (
    <div className="page">
      <PageHeader
        title="格式适配器"
        subtitle="用 JavaScript 兼容千奇百怪的非标准机场格式"
        actions={
          <button className="btn btn-primary" onClick={openCreate}>
            <Plus size={16} />
            新建适配器
          </button>
        }
      />

      <div className="adapter-hero">
        <div className="adapter-hero-icon">
          <Code2 size={26} />
        </div>
        <div>
          <h2>当内置解析器搞不定时，写几行 JS。</h2>
          <p>
            适配器在沙箱中运行，只能看到响应正文和纯函数，没有文件、网络或进程权限。返回统一的节点数组后，转换、过滤、分发全部照常工作。
          </p>
        </div>
        <div className="adapter-hero-badges">
          <Badge tone="purple">goja 沙箱</Badge>
          <Badge tone="blue">4 秒超时</Badge>
          <Badge tone="cyan">运行时扩展</Badge>
        </div>
      </div>

      {error ? <ErrorBanner message={error} onRetry={() => void load()} /> : null}

      {items.length === 0 ? (
        <div className="panel">
          <EmptyState
            icon={<Braces size={26} />}
            title="还没有自定义适配器"
            description="如果某个机场返回了自研 JSON、嵌套 Base64 或特殊文本格式，创建一个适配器把字段映射成标准节点即可。"
            action={
              <button className="btn btn-primary" onClick={openCreate}>
                <Plus size={16} />
                新建适配器
              </button>
            }
          />
        </div>
      ) : (
        <div className="adapter-grid">
          {items.map((a) => (
            <article className="adapter-card" key={a.id}>
              <div className="adapter-card-top">
                <div className="adapter-icon">
                  <Braces size={18} />
                </div>
                <div className="adapter-title">
                  <h3>{a.name}</h3>
                  <span className="mono">{a.slug}</span>
                </div>
                {a.enabled ? (
                  <Badge tone="green" dot>
                    启用
                  </Badge>
                ) : (
                  <Badge tone="gray">停用</Badge>
                )}
              </div>
              <p className="adapter-desc">{a.description || "未填写描述"}</p>
              <div className="adapter-meta">
                <span>{a.script.split("\n").length} 行脚本</span>
                <span>更新于 {formatDateTime(a.updated_at)}</span>
              </div>
              <div className="adapter-actions">
                <button className="btn btn-sm btn-ghost" onClick={() => openEdit(a)}>
                  <Pencil size={14} />
                  编辑与测试
                </button>
                <div className="spacer" />
                <button className="icon-btn danger" title="删除" onClick={() => void remove(a)}>
                  <Trash2 size={16} />
                </button>
              </div>
            </article>
          ))}
        </div>
      )}

      <div className="panel adapter-doc">
        <div className="panel-head">
          <div>
            <h3 className="panel-title">适配器契约</h3>
            <p className="panel-subtitle">最小可用脚本示例，直接复制修改</p>
          </div>
          <button
            className="btn btn-sm btn-ghost"
            onClick={() => {
              navigator.clipboard.writeText(SAMPLE_SCRIPT).then(
                () => toast.success("示例脚本已复制"),
                () => toast.error("复制失败"),
              );
            }}
          >
            <Sparkles size={14} />
            复制示例
          </button>
        </div>
        <div className="doc-grid">
          <div>
            <h4>输入上下文</h4>
            <ul>
              <li>
                <code>ctx.body</code> 原始订阅文本
              </li>
              <li>
                <code>ctx.contentType</code> 响应 Content-Type
              </li>
              <li>
                <code>ctx.url</code> 上游地址
              </li>
              <li>
                <code>ctx.headers</code> 请求头对象
              </li>
              <li>
                <code>b64decode(s)</code> / <code>b64encode(s)</code> / <code>lines(s)</code>
              </li>
            </ul>
          </div>
          <div>
            <h4>返回格式</h4>
            <ul>
              <li>
                返回节点数组，或 <code>{'{ nodes: [...] }'}</code>
              </li>
              <li>每个节点至少有 type、name、server、port</li>
              <li>ss 需要 cipher / password；vmess 需要 uuid</li>
              <li>支持 ws / grpc / h2 / reality / TLS 字段</li>
              <li>失败可 <code>return {'{ error: "..." }'}</code></li>
            </ul>
          </div>
          <div>
            <h4>使用方式</h4>
            <ul>
              <li>新建适配器并保存</li>
              <li>在上游编辑中选择「自定义 JS 适配器」</li>
              <li>抓取时会用脚本解析并缓存节点</li>
              <li>改脚本不会自动重抓，需要手动刷新上游</li>
            </ul>
          </div>
        </div>
      </div>

      <Modal
        open={open}
        onClose={() => setOpen(false)}
        title={form.id ? "编辑适配器" : "新建适配器"}
        subtitle="脚本在服务端沙箱执行；先测试再保存。"
        width="xl"
        footer={
          <>
            <button className="btn btn-ghost" onClick={test} disabled={testing}>
              <FlaskConical size={15} />
              {testing ? "运行中…" : "运行测试"}
            </button>
            <div className="spacer" />
            <button className="btn btn-ghost" onClick={() => setOpen(false)}>
              取消
            </button>
            <button className="btn btn-primary" onClick={save} disabled={saving}>
              {saving ? "保存中…" : "保存适配器"}
            </button>
          </>
        }
      >
        <div className="form-grid">
          <Field label="名称" required>
            <input
              className="input"
              value={form.name}
              placeholder="例如：XX 机场 JSON"
              onChange={(e) => set("name", e.target.value)}
            />
          </Field>
          <Field label="Slug" hint="留空自动生成，保存后用于标识。">
            <input
              className="input mono"
              value={form.slug}
              placeholder="xx-airport-json"
              onChange={(e) => set("slug", e.target.value)}
            />
          </Field>
          <Field label="描述" wide>
            <input
              className="input"
              value={form.description}
              placeholder="这个格式长什么样、适用于哪个机场"
              onChange={(e) => set("description", e.target.value)}
            />
          </Field>
        </div>
        <div className="field-inline">
          <Toggle checked={form.enabled} onChange={(v) => set("enabled", v)} label="启用该适配器" />
        </div>

        <div className="code-editor">
          <div className="code-editor-head">
            <span>
              <Code2 size={14} /> adapter.js
            </span>
            <span>{form.script.split("\n").length} 行</span>
          </div>
          <textarea
            className="code-textarea"
            spellCheck={false}
            value={form.script}
            onChange={(e) => set("script", e.target.value)}
          />
        </div>

        <div className="test-split">
          <div className="test-input">
            <div className="test-input-head">
              <span>测试内容（模拟上游响应）</span>
              <button className="btn btn-sm btn-ghost" onClick={() => setTestBody(SAMPLE_BODY)}>
                填入示例
              </button>
            </div>
            <textarea
              className="code-textarea small"
              spellCheck={false}
              value={testBody}
              onChange={(e) => setTestBody(e.target.value)}
            />
          </div>
          <div className="test-output">
            <div className="test-input-head">
              <span>解析结果</span>
              {testNodes ? (
                <Badge tone="green">
                  <CheckCircle2 size={12} /> {testNodes.length} 个节点
                </Badge>
              ) : null}
            </div>
            {testError ? <div className="form-error">{testError}</div> : null}
            {!testNodes && !testError ? <div className="soft-empty small">点击底部「运行测试」查看节点结果</div> : null}
            {testNodes ? (
              <div className="test-nodes">
                {testNodes.map((n, idx) => (
                  <div className="test-node" key={idx}>
                    <Badge tone="blue">{n.type}</Badge>
                    <strong>{n.name}</strong>
                    <span className="mono">
                      {n.server}:{n.port}
                    </span>
                  </div>
                ))}
              </div>
            ) : null}
          </div>
        </div>

        <div className="adapter-note">
          <ExternalLink size={14} />
          <span>
            适配器没有网络访问能力；如果上游本身需要先请求另一个接口拿 token，请把最终订阅地址填到上游，或改用本地内容粘贴。
          </span>
        </div>
      </Modal>
    </div>
  );
}
