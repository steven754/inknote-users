export async function api(op: string, params: any = {}) {
  const res = await fetch('/api', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-InkNote': '1' },
    body: JSON.stringify({ ...params, op }),
    signal: AbortSignal.timeout(20000),
  })
  const data = await res.json()
  if (!res.ok)
    throw Object.assign(Error(data.error || '请求失败'), { status: res.status })
  return data
}
export const link = (slug: string) =>
  location.origin + '/' + encodeURIComponent(slug)
export function slugFromURL() {
  try {
    return decodeURIComponent(location.pathname.slice(1)) || 'home'
  } catch {
    return ''
  }
}
export async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    const area = document.createElement('textarea')
    area.value = text
    ;(document.querySelector('dialog[open]') || document.body).appendChild(area)
    area.select()
    try {
      if (!document.execCommand('copy')) throw Error('请手动复制')
    } finally {
      area.remove()
    }
  }
}
