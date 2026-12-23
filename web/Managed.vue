<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onUnmounted } from 'vue'
import {
  Plus,
  Settings2,
  ShieldCheck,
  Users,
  Search,
  LogOut,
  Trash2,
  Link2,
  FileText,
  X,
  LockKeyhole,
  Monitor,
  ChevronRight,
  Check,
} from 'lucide-vue-next'
import { api, copy, link } from './io'
import { detect } from './formats'
import { markdownHTML } from './rich'
import pad from './pad.html?raw'
const path = location.pathname,
  slug = path.slice(1),
  token = path.startsWith('/s/') ? path.slice(3) : ''
const view = ref('loading'),
  err = ref(''),
  info = ref(''),
  busy = ref(false),
  tab = ref('notes'),
  me = ref<any>({})
const user = ref(''),
  password = ref(''),
  remember = ref(true),
  notes = ref<any[]>([]),
  accounts = ref<any[]>([]),
  devices = ref<any[]>([]),
  filter = ref(''),
  network = ref(false)
const doc = ref<any>({}),
  html = ref(''),
  popup = ref<HTMLDialogElement>(),
  kind = ref(''),
  pick = ref<any>({}),
  form = ref<any>({}),
  secret = ref(''),
  clearSecret = ref(false),
  renew = ref(false),
  generated = ref(''),
  custom = ref(false),
  hours = ref(24)
const oldPassword = ref('')
const signup = ref('review'),
  confirmPassword = ref(''),
  success = ref(''),
  defaults = ref<any>({})
const scopes: any = {
  private: '仅自己',
  selected: '指定用户',
  users: '所有登录用户',
  public: '公开分享',
}
const periods: any = {
  3600: '1 小时',
  86400: '1 天',
  604800: '7 天',
  2592000: '30 天',
  0: '永久',
}
const times = [3600, 86400, 604800, 2592000, 0]
const items = computed(() =>
  notes.value.filter((n) =>
    (n.slug + ' ' + n.owner + ' ' + n.preview)
      .toLowerCase()
      .includes(filter.value.trim().toLowerCase()),
  ),
)
const menu = [
  ['notes', '便签管理', FileText],
  ['users', '用户管理', Users],
  ['devices', '登录设备', Monitor],
  ['prefs', '默认设置', Settings2],
]
const expire = (t: number) =>
  t
    ? new Date(t * 1000).toLocaleString('zh-CN', {
        month: 'numeric',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
        year: 'numeric',
      })
    : '永久'
const expired = (p: any) => p.until > 0 && p.until * 1000 <= Date.now()
const go = (url: string) => location.assign(url)
const retryPage = () => location.reload()
let timer = 0,
  notifier = 0
function notice(message: string) {
  info.value = message
  clearTimeout(notifier)
  notifier = window.setTimeout(() => (info.value = ''), 2400)
}
async function task(f: () => Promise<any>) {
  if (busy.value) return
  busy.value = true
  err.value = ''
  try {
    await f()
  } catch (e: any) {
    err.value = e.message || '操作未完成'
    if (
      e.status === 401 &&
      !token &&
      view.value !== 'unlock' &&
      kind.value !== 'password'
    ) {
      view.value = 'login'
      popup.value?.close()
    }
  } finally {
    busy.value = false
  }
}
async function refresh() {
  const [n, a] = await Promise.all([api('list'), api('accounts')])
  notes.value = n
  accounts.value = a
  if (me.value.admin) {
    devices.value = await api('sessions')
    let d = await api('defaults')
    network.value = d.ipv6
    defaults.value = d.policy
    signup.value = (await api('registration')).mode
  }
}
async function fresh() {
  const data = await api('create')
  go(link(data.slug))
}
async function load() {
  clearTimeout(timer)
  try {
    if (token) {
      const x = await api('public', { token })
      await read(x)
      return
    }
    signup.value = (await api('registration')).mode
    if (path === '/register') {
      view.value = signup.value === 'closed' ? 'login' : 'register'
      return
    }
    me.value = await api('me')
    if (path === '/admin') {
      await refresh()
      view.value = 'admin'
      return
    }
    if (path === '/' || path === '/login') {
      await fresh()
      return
    }
    const x = await api('get', { slug })
    if (!x.writable) {
      await read(x)
      return
    }
    doc.value = x
    view.value = 'editor'
    await nextTick()
    const main = new DOMParser()
      .parseFromString(pad, 'text/html')
      .querySelector('main')!
    document.body.append(document.importNode(main, true))
    window.addEventListener('inknote-share', () =>
      task(() => settings({ slug, id: x.id, owner: x.user })),
    )
    await import('./pad')
  } catch (e: any) {
    if (view.value === 'editor') {
      document.querySelector('main')?.remove()
    }
    if (e.status === 401 && !token) {
      view.value = 'login'
      return
    }
    if (e.status === 423) {
      view.value = 'unlock'
      doc.value = {}
      html.value = ''
      return
    }
    err.value = e.message || '连接失败'
    view.value = 'error'
    doc.value = {}
    html.value = ''
  }
}
async function read(x: any) {
  const lang = x.lang === 'auto' ? detect(x.text) : x.lang
  html.value = lang === 'markdown' ? await markdownHTML(x.text) : ''
  doc.value = x
  view.value = 'read'
  timer = window.setTimeout(load, 5000)
}
function switchView(v: string) {
  password.value = ''
  confirmPassword.value = ''
  err.value = ''
  success.value = ''
  view.value = v
}
async function signupMode(e: Event) {
  const sel = e.target as HTMLSelectElement
  if (
    sel.value === 'open' &&
    !confirm(
      '新账号无需审核即可登录，也能访问分享给所有登录用户的便签。确认开放注册？',
    )
  ) {
    sel.value = signup.value
    return
  }
  try {
    signup.value = (await api('registration', { mode: sel.value })).mode
    notice('注册方式已更新')
  } finally {
    sel.value = signup.value
  }
}
async function review(n: any, mode: string) {
  if (mode === 'reject' && !confirm('拒绝这条注册申请？')) return
  await api('user', { user: n.user, mode })
  await refresh()
}
async function login() {
  if (view.value === 'register') {
    if (confirmPassword.value !== password.value) {
      err.value = '两次输入的密码不同'
      return
    }
    const result = await api('register', {
      user: user.value,
      password: password.value,
    })
    switchView('login')
    success.value = result.pending
      ? '注册已提交，请等待管理员通过后登录。'
      : '注册成功，请登录。'
    return
  }
  if (view.value === 'unlock')
    await api(token ? 'publicUnlock' : 'unlock', {
      token,
      slug,
      password: password.value,
    })
  else
    await api('login', {
      user: user.value,
      password: password.value,
      remember: remember.value,
    })
  password.value = ''
  if (path === '/register') {
    location.replace('/')
    return
  }
  await load()
}
async function logout() {
  await api('logout')
  location.replace('/login')
}
async function show(k: string) {
  kind.value = k
  err.value = ''
  await nextTick()
  popup.value?.showModal()
}
async function settings(n?: any) {
  pick.value = n || {}
  accounts.value = await api('accounts')
  const p = n
    ? await api('policy', { slug: n.slug })
    : (await api('defaults')).policy
  pick.value = { ...pick.value, shared: p.scope !== 'private' }
  form.value = { ...p, members: p.members || [] }
  secret.value = ''
  clearSecret.value = false
  renew.value = false
  generated.value = ''
  custom.value = !times.includes(p.ttl)
  hours.value = p.ttl / 3600 || 24
  await show(n ? 'share' : 'defaults')
}
async function save() {
  const p = { ...form.value }
  if (p.scope !== 'selected') p.members = []
  if (['public', 'private'].includes(p.scope)) p.edit = false
  if (custom.value) p.ttl = Math.round(hours.value * 3600)
  if (!p.ttl) p.sliding = false
  if (kind.value === 'defaults') {
    if (
      p.scope === 'public' &&
      !confirm('所有新便签都将默认生成公开只读链接，确认继续？')
    )
      return
    await api('defaults', { mode: 'set', policy: p, confirm: true })
    popup.value?.close()
    await refresh()
    notice('默认设置已更新')
    return
  }
  const x = await api('settings', {
    slug: pick.value.slug,
    id: pick.value.id,
    version: p.version,
    policy: p,
    password: secret.value,
    removePassword: clearSecret.value,
    renew: renew.value,
  })
  window.dispatchEvent(new Event('inknote-policy'))
  if (view.value === 'admin') await refresh()
  if (x.scope === 'private') {
    popup.value?.close()
    notice('已设为仅自己可见')
    return
  }
  generated.value =
    x.scope === 'public'
      ? location.origin + '/s/' + x.token
      : link(pick.value.slug)
  form.value = x
  kind.value = 'link'
}
async function duplicate() {
  await copy(generated.value)
  notice('链接已复制')
}
async function revoke(n: any) {
  if (!confirm('取消 /' + n.slug + ' 的分享？之后只有创建者能访问。')) return
  await api('revokeShare', {
    slug: n.slug,
    id: n.id,
    version: n.version,
    confirm: true,
  })
  await refresh()
}
async function remove(n: any) {
  if (!confirm('确定永久删除 /' + n.slug + '？所有分享链接也将失效。')) return
  await api('delete', {
    slug: n.slug,
    id: n.id,
    version: n.version,
    confirm: true,
  })
  await refresh()
}
async function changePassword() {
  if (confirmPassword.value !== password.value) {
    err.value = '两次输入的密码不同'
    return
  }
  await api('changePassword', {
    password: oldPassword.value,
    newPassword: password.value,
  })
  location.replace('/login')
}
async function account(n?: any) {
  pick.value = n || {}
  user.value = n?.user || ''
  password.value = ''
  await show('account')
}
async function changeUser(n?: any) {
  await api(
    'user',
    n
      ? { mode: 'disable', user: n.user, disabled: !n.disabled }
      : {
          mode: pick.value.user ? 'reset' : 'create',
          user: user.value,
          password: password.value,
        },
  )
  password.value = ''
  popup.value?.close()
  await refresh()
}
async function ipv6() {
  if (
    !network.value &&
    !confirm(
      '开启 IPv6 可能让公网直接访问这台 NAS 的墨签服务。请确认已配置防火墙和加密访问，仍要开启？',
    )
  )
    return
  network.value = await api('network', { ipv6: !network.value, confirm: true })
}
onMounted(load)
onUnmounted(() => clearTimeout(timer))
</script>
<template>
  <div class="mn" :class="{ floating: view === 'editor' }">
    <div v-if="view === 'loading'" class="center">正在打开墨签…</div>
    <div
      v-if="['login', 'register', 'unlock', 'error'].includes(view)"
      class="center"
    >
      <form class="card auth" @submit.prevent="task(login)">
        <div class="brand">
          <img src="/logo.png" />墨签 <small>InkNote</small>
        </div>
        <h1>
          {{
            view === 'error' &&
            ['/', '/login', '/admin', '/register'].includes(path)
              ? '暂时无法打开墨签'
              : view === 'register'
                ? '注册墨签'
                : view === 'login'
                  ? '登录墨签'
                  : view === 'unlock'
                    ? '这张便签受密码保护'
                    : '无法打开便签'
          }}
        </h1>
        <p v-if="view === 'login'">
          请使用墨签账号登录。保留数据重装后，请使用原管理员账号和重装时设置的新密码。
        </p>
        <template v-if="view !== 'error'">
          <label v-if="view !== 'unlock'"
            >账号<input
              v-model.trim="user"
              maxlength="32"
              placeholder="输入账号"
              autocomplete="username"
              required
              autofocus
          /></label>
          <label
            >{{ view === 'unlock' ? '分享密码' : '密码'
            }}<input
              type="password"
              v-model="password"
              :autocomplete="
                view === 'register' ? 'new-password' : 'current-password'
              "
              required
          /></label>
          <template v-if="view === 'register'"
            ><label
              >确认密码<input
                type="password"
                v-model="confirmPassword"
                required
                autocomplete="new-password"
            /></label>
            <p>
              密码长度 8–72 字节。{{
                signup === 'review'
                  ? '管理员批准后即可登录。'
                  : '注册完成后即可登录。'
              }}
            </p></template
          >
          <label v-if="view === 'login'" class="inline"
            ><input type="checkbox" v-model="remember" />记住此设备 30 天</label
          >
          <button class="primary wide" :disabled="busy">
            {{
              view === 'register'
                ? '提交注册'
                : view === 'login'
                  ? '登录'
                  : '打开便签'
            }}
            <ChevronRight />
          </button>
          <p v-if="success" class="success">{{ success }}</p>
          <button
            type="button"
            class="wide"
            v-if="view === 'login' && signup !== 'closed'"
            @click="switchView('register')"
          >
            注册新账号
          </button>
          <button
            type="button"
            class="wide"
            v-if="view === 'register'"
            @click="switchView('login')"
          >
            返回登录
          </button>
        </template>
        <p v-if="err" class="error">{{ err }}</p>
        <div v-if="view === 'error'" class="row">
          <button type="button" class="primary" @click="retryPage">
            重新加载
          </button>
          <a v-if="path !== '/'" href="/">返回首页</a>
        </div>
      </form>
    </div>
    <div v-if="view === 'read'" class="reader card">
      <div class="row">
        <div class="brand"><img src="/logo.png" />墨签</div>
        <span class="badge"><LockKeyhole /> 仅查看</span>
      </div>
      <article v-if="html" v-html="html"></article>
      <pre v-else>{{ doc.text || '这张便签是空的' }}</pre>
      <small
        >分享截止
        {{
          expire(
            Math.min(doc.until || Infinity, doc.expires || Infinity) ===
              Infinity
              ? 0
              : Math.min(doc.until || Infinity, doc.expires || Infinity),
          )
        }}</small
      >
    </div>
    <div v-if="view === 'admin'" class="workspace" :inert="busy">
      <aside>
        <div class="brand">
          <img src="/logo.png" />墨签 <small>InkNote</small>
        </div>
        <nav>
          <template v-for="[id, title, icon] in menu" :key="id"
            ><button
              v-if="me.admin || id === 'notes'"
              :class="{ active: tab === id }"
              @click="
                () => {
                  tab = id
                  task(refresh)
                }
              "
            >
              <component :is="icon" />{{ title }}
            </button></template
          >
        </nav>
        <div class="exit">
          <button @click="show('password')"><LockKeyhole />修改密码</button>
          <button @click="task(logout)"><LogOut />{{ me.user }} · 退出</button>
        </div>
      </aside>
      <section class="area">
        <div class="row top">
          <h1>{{ menu.find((x) => x[0] === tab)?.[1] }}</h1>
          <button class="primary" v-if="tab === 'notes'" @click="task(fresh)">
            <Plus />新建便签
          </button>
          <button class="primary" v-if="tab === 'users'" @click="account()">
            <Plus />创建用户
          </button>
        </div>
        <p v-if="err && !popup?.open" class="error">{{ err }}</p>
        <template v-if="tab === 'notes'">
          <div class="row toolbar">
            <div class="search">
              <Search /><input
                v-model="filter"
                placeholder="搜索地址、正文或创建者"
              />
            </div>
            <small>{{ items.length }} 张便签</small>
          </div>
          <div class="card rows">
            <div v-if="!items.length" class="empty">
              <FileText />
              <h3>{{ filter ? '没有匹配的便签' : '还没有便签' }}</h3>
              <p>新建便签后，可以在这里设置分享对象和有效期。</p>
            </div>
            <div class="entry" v-for="n in items" :key="n.id">
              <div class="summary">
                <a v-if="n.owner === me.user" :href="link(n.slug)"
                  >/{{ n.slug }}</a
                ><b v-else>/{{ n.slug }}</b>
                <span class="badge"
                  >{{
                    n.policy.scope !== 'private' && expired(n.policy)
                      ? '分享已过期'
                      : scopes[n.policy.scope]
                  }}{{ n.policy.edit ? ' · 可编辑' : ''
                  }}<LockKeyhole v-if="n.protected"
                /></span>
                <p>
                  {{
                    n.owner === me.user
                      ? n.preview || '空白便签'
                      : '创建者 · ' + n.owner
                  }}
                </p>
              </div>
              <div class="deadline">
                <template v-if="n.policy.scope !== 'private'"
                  ><small>分享截止</small>{{ expire(n.policy.until) }}</template
                ><small>便签到期</small>{{ expire(n.expires) }}
              </div>
              <div v-if="n.owner === me.user" class="inline">
                <button @click="task(() => settings(n))">
                  <Settings2 />设置</button
                ><button
                  :aria-label="'删除 ' + n.slug"
                  @click="task(() => remove(n))"
                >
                  <Trash2 />
                </button>
              </div>
              <button
                v-else-if="n.policy.scope !== 'private'"
                @click="task(() => revoke(n))"
              >
                取消分享
              </button>
            </div>
          </div></template
        >
        <div class="card rows" v-if="tab === 'users'">
          <div class="entry">
            <div>
              <b>用户注册</b>
              <p>注册账号仅用于墨签，不会创建 NAS 系统用户。</p>
            </div>
            <select
              aria-label="注册方式"
              :disabled="busy"
              style="width: auto"
              :value="signup"
              @change="(e) => task(() => signupMode(e))"
            >
              <option value="review">管理员审核</option>
              <option value="open">开放注册</option>
              <option value="closed">关闭注册</option>
            </select>
          </div>
          <div class="entry" v-for="n in accounts" :key="n.user">
            <b>{{ n.user }}</b><small>{{
              n.admin
                ? '管理员'
                : n.pending
                  ? '待审核'
                  : n.disabled
                    ? '已禁用'
                    : '正常'
            }}</small>
            <div class="inline" v-if="n.pending">
              <button @click="task(() => review(n, 'reject'))">拒绝</button
              ><button
                class="primary"
                @click="task(() => review(n, 'approve'))"
              >
                通过
              </button>
            </div>
            <div class="inline" v-else-if="!n.admin">
              <button @click="account(n)">重置密码</button
              ><button @click="task(() => changeUser(n))">
                {{ n.disabled ? '启用' : '禁用' }}
              </button>
            </div>
          </div>
        </div>
        <div class="card rows" v-if="tab === 'devices'">
          <div class="entry" v-for="d in devices" :key="d.id">
            <div class="summary">
              <b>{{ d.user }}</b>
              <p>{{ d.agent }}</p>
            </div>
            <small>到期 {{ expire(d.until) }}</small
            ><button
              v-if="!d.current"
              @click="
                task(async () => {
                  await api('revokeSession', { id: d.id })
                  await refresh()
                })
              "
            >
              撤销登录</button
            ><span v-else class="badge">本设备</span>
          </div>
        </div>
        <div class="card rows" v-if="tab === 'prefs'">
          <div class="entry">
            <div>
              <b>新便签默认权限</b>
              <p>
                {{ scopes[defaults.scope] }} · 便签保留
                {{ periods[defaults.lifetime] }}
              </p>
            </div>
            <button @click="task(() => settings())">修改默认值</button>
          </div>
          <div class="entry">
            <div>
              <b>IPv6 监听</b>
              <p>
                默认关闭。开启后可能从公网直接访问，请先配置防火墙和 HTTPS。
              </p>
            </div>
            <button @click="task(ipv6)">
              {{ network ? '关闭 IPv6' : '开启 IPv6' }}
            </button>
          </div>
        </div>
      </section>
    </div>
    <dialog
      ref="popup"
      @close="
        () => {
          kind = ''
          secret = ''
          password = ''
          confirmPassword = ''
          oldPassword = ''
          err = ''
        }
      "
    >
      <div class="row">
        <h2>
          {{
            {
              password: '修改密码',
              share: '分享设置',
              defaults: '新便签默认设置',
              account: pick.user ? '重置密码' : '创建用户',
              link: '分享链接',
            }[kind]
          }}
        </h2>
        <button aria-label="关闭" @click="popup?.close()"><X /></button>
      </div>
      <form v-if="kind === 'password'" @submit.prevent="task(changePassword)">
        <label
          >当前密码<input
            type="password"
            v-model="oldPassword"
            autocomplete="current-password"
            required
        /></label>
        <label
          >新密码<input
            type="password"
            v-model="password"
            autocomplete="new-password"
            placeholder="8–72 字节"
            required
        /></label>
        <label
          >确认密码<input
            type="password"
            v-model="confirmPassword"
            autocomplete="new-password"
            required
        /></label>
        <p>保存后所有设备均需重新登录。</p>
        <button class="primary wide" :disabled="busy">保存新密码</button>
      </form>
      <form
        v-if="kind === 'account'"
        @submit.prevent="task(() => changeUser())"
      >
        <label
          >账号<input
            required
            maxlength="32"
            :readonly="!!pick.user"
            v-model.trim="user"
            autocomplete="off"
        /></label>
        <label
          >新密码<input
            required
            type="password"
            v-model="password"
            autocomplete="new-password"
            placeholder="8–72 字节"
        /></label>
        <button class="primary wide" :disabled="busy">保存</button>
      </form>
      <form
        v-if="['share', 'defaults'].includes(kind)"
        @submit.prevent="task(save)"
      >
        <label
          >访问范围<select v-model="form.scope">
            <option v-for="(title, id) in scopes" :value="id">
              {{ title }}
            </option>
          </select></label
        >
        <div class="members" v-if="form.scope === 'selected'">
          <label
            v-for="a in accounts.filter(
              (a) => !a.disabled && !a.pending && a.user !== pick.owner,
            )"
            class="inline"
            ><input type="checkbox" v-model="form.members" :value="a.user" />{{
              a.user
            }}</label
          >
          <small
            v-if="
              !accounts.some(
                (a) => !a.disabled && !a.pending && a.user !== pick.owner,
              )
            "
            >请先在后台创建其他用户。</small
          >
        </div>
        <label v-if="['selected', 'users'].includes(form.scope)"
          >操作权限<select v-model="form.edit">
            <option :value="false">仅查看</option>
            <option :value="true">允许编辑</option>
          </select></label
        >
        <p class="hint" v-if="form.scope === 'public'">
          <ShieldCheck />获得长链接的人可以查看，不能编辑。四位地址仍需登录。
        </p>
        <template v-if="form.scope !== 'private'">
          <label
            >分享有效期<select
              :value="custom ? 'custom' : form.ttl"
              @change="
                (e) => {
                  custom = e.target.value === 'custom'
                  if (!custom) form.ttl = Number(e.target.value)
                }
              "
            >
              <option v-for="v in times" :value="v">{{ periods[v] }}</option>
              <option value="custom">自定义时长</option>
            </select></label
          >
          <label v-if="custom"
            >自定义小时数<input
              type="number"
              required
              min="0.1"
              max="87600"
              step="0.1"
              v-model.number="hours"
          /></label>
          <label v-if="custom || form.ttl" class="inline"
            ><input
              type="checkbox"
              v-model="form.sliding"
            />正文或格式修改后重新计时</label
          >
          <template v-if="kind === 'share'">
            <label v-if="!clearSecret"
              >分享密码（可选）<input
                type="password"
                v-model="secret"
                autocomplete="new-password"
                :placeholder="
                  form.protected ? '留空保留原密码' : '4–72 字节，留空不设置'
                "
            /></label>
            <label v-if="form.protected" class="inline"
              ><input
                type="checkbox"
                v-model="clearSecret"
                @change="secret = ''"
              />移除原密码</label
            >
            <label v-if="form.until || form.token" class="inline"
              ><input type="checkbox" v-model="renew" />从现在重新计时{{
                form.scope === 'public' ? '，旧链接失效' : ''
              }}</label
            >
          </template></template
        >
        <label
          >便签保留时间<select v-model="form.lifetime">
            <option v-for="v in times" :value="v">
              {{ v ? '最后修改后 ' + periods[v] : periods[v] }}
            </option>
          </select></label
        >
        <small
          >分享过期后，便签仍由创建者保留。便签过期会删除正文，分享也随之失效。</small
        >
        <p v-if="pick.owner && pick.owner !== me.user" class="error">
          正在修改 {{ pick.owner }} 的便签权限
        </p>
        <div class="row actions">
          <button
            v-if="kind === 'share' && pick.shared"
            type="button"
            class="danger"
            @click="
              () => {
                form.scope = 'private'
                task(save)
              }
            "
          >
            取消分享</button
          ><button class="primary" :disabled="busy">
            <Check />{{
              kind === 'share' && form.scope !== 'private'
                ? '保存并获取链接'
                : '保存设置'
            }}
          </button>
        </div>
      </form>
      <div v-if="kind === 'link'">
        <p>
          {{ scopes[form.scope] }} · {{ form.edit ? '允许编辑' : '仅查看' }} ·
          {{ form.protected ? '需要分享密码' : '无额外密码' }}
        </p>
        <label
          >分享链接<input
            readonly
            :value="generated"
            @click="(e) => e.target.select()"
        /></label>
        <p v-if="expired(form)" class="error">该分享到期，请重新设置有效期。</p>
        <button
          class="primary wide"
          @click="task(duplicate)"
          :disabled="expired(form)"
        >
          <Link2 />复制链接
        </button>
      </div>
      <p v-if="err" class="error">{{ err }}</p>
      <p v-if="info && kind" class="success">{{ info }}</p>
    </dialog>
    <div v-if="info && !popup?.open" role="status" class="toast">
      {{ info }}
    </div>
  </div>
</template>
