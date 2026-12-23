// The developers' page (docs/OPEN_API_DESIGN.md §6.9, Q16): what the server
// says of its routes (openapi.json) made into a list, examples in five
// languages and a Postman collection. Pure functions, tested in
// tests/devcode.test.mjs; nothing here may import a module without its
// extension (the tests run the .ts as it is).

/* eslint-disable @typescript-eslint/no-explicit-any */
export type Schema = Record<string, any>
export type Spec = Record<string, any>

// descriptionZh, noteZh, summaryZh: the Chinese of the same sentence, when the
// description gives one (x-hippo-description-zh, x-hippo-summary-zh)
export interface Param { name: string; in: string; required: boolean; description?: string; descriptionZh?: string }
// a field of a body or of an answer, by where it is: lines[].name
export interface Field { name: string; type: string; note: string; noteZh?: string; required: boolean }
export interface Op {
  method: string
  path: string
  summary: string
  summaryZh?: string
  tag: string
  perms: string[]
  limit: string
  money: boolean
  params: Param[]
  body: Schema | null
  // the body's fields, and the answer's when the call went through, with
  // the status it answers then (200, 201)
  bodyFields: Field[]
  status: string
  returns: Field[]
  // on its way out: since when its answers say so (Deprecation), the day it
  // stops answering (Sunset), what to call instead
  retiring?: { since: string; sunset: string; instead: string }
  // signs in with nothing (the platform's token route)
  open: boolean
}

// refOf is what a schema is once what it points at is looked up
// ({"$ref": "#/components/schemas/order"}), with whether it may be null too
// (anyOf with null, or null among its types).
function refOf(s: Schema | null | undefined, spec: Spec): { s: Schema; nullable: boolean } {
  let nullable = false
  for (let i = 0; s && i < 8; i++) {
    if (Array.isArray(s.anyOf)) {
      nullable = nullable || s.anyOf.some((x: Schema) => x?.type === 'null')
      s = s.anyOf.find((x: Schema) => x?.type !== 'null')
    } else if (typeof s.$ref === 'string') {
      s = spec?.components?.schemas?.[s.$ref.split('/').pop() ?? '']
    } else break
  }
  return { s: s ?? {}, nullable }
}

// typeOf says a field's type in a word or two: string, integer | null,
// string[] for a list of words; a list of things is array, its fields follow.
function typeOf(schema: Schema, spec: Spec): string {
  const { s, nullable } = refOf(schema, spec)
  const types: string[] = (Array.isArray(s.type) ? s.type : s.type ? [s.type] : []).slice()
  if (nullable && !types.includes('null')) types.push('null')
  const i = types.indexOf('array')
  if (i >= 0 && s.items) {
    const item = refOf(s.items, spec).s
    if (typeof item.type === 'string' && item.type !== 'object' && item.type !== 'array') types[i] = item.type + '[]'
  }
  return types.join(' | ')
}

// zhOf is the Chinese of a thing's description, '' when the spec gives none.
export const zhOf = (thing: Record<string, any> | null | undefined): string => thing?.['x-hippo-description-zh'] ?? ''

// said picks what a reader is shown of a sentence the spec says in English
// and, for most, in Chinese too: the Chinese for a reader of Chinese when
// there is one.
export const said = (chinese: boolean, en: string | undefined, zh: string | undefined): string => (chinese && zh) || en || ''

// fieldsOf lists a schema's fields a line each, by where they are (lines[]
// each of a list, by_day{} each value of a table by a key that is data).
export function fieldsOf(schema: Schema | null | undefined, spec: Spec = {}, at = '', depth = 0, out: Field[] = []): Field[] {
  if (!schema || depth > 8) return out
  const { s } = refOf(schema, spec)
  for (const [k, v] of Object.entries<Schema>(s.properties ?? {})) {
    const name = at ? at + '.' + k : k
    out.push({ name, type: typeOf(v, spec), note: v?.description ?? refOf(v, spec).s.description ?? '', noteZh: zhOf(v) || zhOf(refOf(v, spec).s), required: Array.isArray(s.required) && s.required.includes(k) })
    fieldsOf(v, spec, name, depth + 1, out)
  }
  if (s.items) fieldsOf(s.items, spec, at + '[]', depth + 1, out)
  if (s.additionalProperties && typeof s.additionalProperties === 'object') {
    const v = s.additionalProperties as Schema
    const inner = refOf(v, spec).s
    if (!inner.properties && !inner.items) out.push({ name: at + '{}', type: typeOf(v, spec), note: v.description ?? '', noteZh: zhOf(v), required: false })
    fieldsOf(v, spec, at + '{}', depth + 1, out)
  }
  return out
}

// answerOf is the status an operation answers with when the call went
// through and that answer's schema, when the spec says.
function answerOf(op: Record<string, any>): { status: string; schema: Schema | null } {
  for (const [code, r] of Object.entries<any>(op.responses ?? {})) {
    const schema = r?.content?.['application/json']?.schema
    if (code.startsWith('2') && schema) return { status: code, schema }
  }
  return { status: '', schema: null }
}

// opsOf lists a spec's operations, by tag then path then method.
export function opsOf(spec: Spec): Op[] {
  const out: Op[] = []
  for (const [path, ops] of Object.entries<Record<string, any>>(spec?.paths ?? {})) {
    for (const [method, op] of Object.entries<any>(ops)) {
      const body = op.requestBody?.content?.['application/json']?.schema ?? null
      const answer = answerOf(op)
      out.push({
        method: method.toUpperCase(), path, summary: op.summary ?? '', summaryZh: op['x-hippo-summary-zh'] ?? '', tag: (op.tags ?? [])[0] ?? '',
        perms: op['x-hippo-permissions'] ?? [], limit: op['x-hippo-limit'] ?? '', money: !!op['x-hippo-money'],
        params: (op.parameters ?? []).map((p: any) => ({ name: p.name, in: p.in, required: !!p.required, description: p.description, descriptionZh: zhOf(p) })),
        body, bodyFields: fieldsOf(body, spec), status: answer.status, returns: fieldsOf(answer.schema, spec),
        open: Array.isArray(op.security) && op.security.length === 0,
        ...(op.deprecated ? { retiring: { since: op['x-hippo-deprecated-since'] ?? '', sunset: op['x-hippo-sunset'] ?? '', instead: op['x-hippo-instead'] ?? '' } } : {}),
      })
    }
  }
  const order = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE']
  return out.sort((a, b) => a.tag.localeCompare(b.tag) || a.path.localeCompare(b.path) || order.indexOf(a.method) - order.indexOf(b.method))
}

// opID names an operation in the page's address (#op-post-orders-order-accept).
export const opID = (op: Pick<Op, 'method' | 'path'>) =>
  'op-' + (op.method + op.path).toLowerCase().replace(/[{}]/g, '').replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '')

// a sample value for a path's place: an order by its order number
// (docs/ORDER_NO_DESIGN.md §5.2), a platform's order by its own number, a
// business day as a date
function pathValue(name: string): string {
  if (name === 'shop') return 'SHOP-1'
  if (name === 'no') return 'GF-1001'
  if (name === 'order') return '20261215123541482912'
  if (name === 'day') return '2026-12-15'
  return '1001'
}

// urlOf is the operation's address with samples in its places.
export function urlOf(base: string, path: string): string {
  return base.replace(/\/$/, '') + path.replace(/\{(\w+)\}/g, (_, n) => pathValue(n))
}

// exampleOf makes a body that the schema takes: defaults, the first of a
// list of choices, a line of each array; strings say what goes there.
export function exampleOf(s: Schema | null | undefined, name = ''): unknown {
  if (!s) return null
  if (s.example !== undefined) return s.example
  if (s.default !== undefined) return s.default
  if (Array.isArray(s.enum) && s.enum.length) return s.enum[0]
  const type = Array.isArray(s.type) ? s.type.find((x: string) => x !== 'null') : s.type
  switch (type) {
    case 'object': {
      if (!s.properties) return {}
      const out: Record<string, unknown> = {}
      for (const [k, v] of Object.entries<Schema>(s.properties)) out[k] = exampleOf(v, k)
      return out
    }
    case 'array': return [exampleOf(s.items, name)]
    case 'integer': case 'number': return typeof s.minimum === 'number' ? s.minimum : 1
    case 'boolean': return false
    case 'string':
      if (s.format === 'date-time') return '2026-01-31T12:00:00Z'
      return name ? `<${name}>` : '<text>'
  }
  return null
}

// pyLiteral writes a JSON value as Python.
export function pyLiteral(v: unknown, indent = ''): string {
  if (v === null || v === undefined) return 'None'
  if (v === true) return 'True'
  if (v === false) return 'False'
  if (typeof v === 'number') return String(v)
  if (typeof v === 'string') return JSON.stringify(v)
  const inner = indent + '    '
  if (Array.isArray(v)) return v.length ? '[\n' + v.map(x => inner + pyLiteral(x, inner)).join(',\n') + '\n' + indent + ']' : '[]'
  const e = Object.entries(v as Record<string, unknown>)
  return e.length ? '{\n' + e.map(([k, x]) => `${inner}${JSON.stringify(k)}: ${pyLiteral(x, inner)}`).join(',\n') + '\n' + indent + '}' : '{}'
}

export const LANGS = ['curl', 'js', 'python', 'go', 'php'] as const
export type Lang = typeof LANGS[number]

// sample is the operation called in a language. token is what goes in the
// Authorization header (an environment variable's name in the programs).
export function sample(lang: Lang, op: Op, base: string, envVar = 'HIPPO_KEY'): string {
  const url = urlOf(base, op.path)
  const write = op.method !== 'GET' && op.method !== 'DELETE'
  const idem = write && op.params.some(p => p.in === 'header' && p.name === 'Idempotency-Key')
  const body = write && op.body ? JSON.stringify(exampleOf(op.body)) : ''
  const pretty = write && op.body ? JSON.stringify(exampleOf(op.body), null, 2) : ''
  const auth = !op.open
  switch (lang) {
    case 'curl': {
      const l = [`curl -X ${op.method} '${url}'`]
      if (auth) l.push(`  -H "Authorization: Bearer $${envVar}"`)
      if (idem) l.push(`  -H "Idempotency-Key: $IDEM_KEY"`)
      if (body) l.push(`  -H 'Content-Type: application/json'`, `  -d '${body.replace(/'/g, `'\\''`)}'`)
      // one key per operation: the same one again when it is sent again
      return (idem ? 'IDEM_KEY=$(uuidgen)  # send the same key again when you retry\n' : '') + l.join(' \\\n')
    }
    case 'js': {
      const h = [auth ? `Authorization: 'Bearer ' + process.env.${envVar}` : '', idem ? `'Idempotency-Key': key` : '', body ? `'Content-Type': 'application/json'` : '']
        .filter(Boolean)
      return [
        idem ? '// one key per operation: send the same one again when you retry\nconst key = crypto.randomUUID()' : '',
        `const res = await fetch('${url}', {`,
        `  method: '${op.method}',`,
        h.length ? `  headers: { ${h.join(', ')} },` : '',
        body ? `  body: JSON.stringify(${pretty.replace(/\n/g, '\n  ')}),` : '',
        '})',
        'const out = await res.json()',
        'if (!res.ok) throw new Error(`${out.error.code}: ${out.error.message} (${out.error.request_id})`)',
      ].filter(Boolean).join('\n')
    }
    case 'python': {
      const h = [auth ? `"Authorization": "Bearer " + os.environ["${envVar}"]` : '', idem ? `"Idempotency-Key": key` : ''].filter(Boolean)
      const args = [`"${url}"`, h.length ? `headers={${h.join(', ')}}` : '', body ? `json=${pyLiteral(exampleOf(op.body), '')}` : '', 'timeout=15'].filter(Boolean)
      return [
        'import os' + (idem ? ', uuid' : '') + '\nimport requests\n',
        idem ? '# one key per operation: send the same one again when you retry\nkey = str(uuid.uuid4())' : '',
        `res = requests.${op.method.toLowerCase()}(${args.join(', ')})`,
        'out = res.json()',
        'if not res.ok:\n    raise RuntimeError(f"{out[\'error\'][\'code\']}: {out[\'error\'][\'message\']}")',
      ].filter(Boolean).join('\n')
    }
    case 'go': {
      return [
        body ? `body := strings.NewReader(\`${pretty}\`)` : '',
        `req, err := http.NewRequest("${op.method}", "${url}", ${body ? 'body' : 'nil'})`,
        'if err != nil {\n\treturn err\n}',
        auth ? `req.Header.Set("Authorization", "Bearer "+os.Getenv("${envVar}"))` : '',
        idem ? '// one key per operation: send the same one again when you retry\nkey := uuid.NewString() // github.com/google/uuid\nreq.Header.Set("Idempotency-Key", key)' : '',
        body ? 'req.Header.Set("Content-Type", "application/json")' : '',
        'res, err := http.DefaultClient.Do(req)',
        'if err != nil {\n\treturn err\n}',
        'defer res.Body.Close()',
        'var out map[string]any\nif err := json.NewDecoder(res.Body).Decode(&out); err != nil {\n\treturn err\n}',
        'if res.StatusCode >= 300 {\n\treturn fmt.Errorf("%v", out["error"])\n}',
      ].filter(Boolean).join('\n')
    }
    case 'php': {
      const h = [auth ? `'Authorization: Bearer ' . getenv('${envVar}')` : '', idem ? `'Idempotency-Key: ' . $key` : '', body ? `'Content-Type: application/json'` : '']
        .filter(Boolean)
      return [
        '<?php',
        idem ? '// one key per operation: send the same one again when you retry\n$key = bin2hex(random_bytes(16));' : '',
        `$ch = curl_init('${url}');`,
        'curl_setopt_array($ch, [',
        `    CURLOPT_CUSTOMREQUEST => '${op.method}',`,
        h.length ? `    CURLOPT_HTTPHEADER => [${h.join(', ')}],` : '',
        body ? `    CURLOPT_POSTFIELDS => '${body.replace(/\\/g, '\\\\').replace(/'/g, "\\'")}',` : '',
        '    CURLOPT_RETURNTRANSFER => true,',
        ']);',
        '$out = json_decode(curl_exec($ch), true);',
        "if (curl_getinfo($ch, CURLINFO_RESPONSE_CODE) >= 300) {\n    throw new Exception($out['error']['code'] . ': ' . $out['error']['message']);\n}",
      ].filter(Boolean).join('\n')
    }
  }
}

// verifySample checks a webhook's signature (Standard Webhooks) in a
// language: HMAC-SHA256 of "id.timestamp.body" with the secret after
// whsec_ (base64), compared with each "v1,…" of the header; a message more
// than 5 minutes old is refused.
export function verifySample(lang: Lang): string {
  switch (lang) {
    case 'curl':
      return [
        '# a message as you received it: check it with openssl',
        'secret_b64="${WHSEC#whsec_}"',
        'payload="$WEBHOOK_ID.$WEBHOOK_TIMESTAMP.$(cat body.json)"',
        'printf \'%s\' "$payload" | openssl dgst -sha256 -mac HMAC -macopt hexkey:$(printf \'%s\' "$secret_b64" | base64 -d | xxd -p -c 256) -binary | base64',
        '# compare with each "v1,…" in the webhook-signature header',
      ].join('\n')
    case 'js':
      return [
        "import crypto from 'node:crypto'",
        '',
        '// raw: the body exactly as it came, before any JSON parsing',
        'export function verify(raw, headers, secret) {',
        "  const id = headers['webhook-id'], ts = headers['webhook-timestamp']",
        "  if (Math.abs(Date.now() / 1000 - Number(ts)) > 300) return false",
        "  const key = Buffer.from(secret.replace(/^whsec_/, ''), 'base64')",
        "  const want = crypto.createHmac('sha256', key).update(`${id}.${ts}.${raw}`).digest('base64')",
        "  return String(headers['webhook-signature']).split(' ').some(s => s.startsWith('v1,') &&",
        "    s.length === want.length + 3 && crypto.timingSafeEqual(Buffer.from(s.slice(3)), Buffer.from(want)))",
        '}',
      ].join('\n')
    case 'python':
      return [
        'import base64, hashlib, hmac, time',
        '',
        '# raw: the body bytes exactly as they came',
        'def verify(raw: bytes, headers, secret: str) -> bool:',
        '    msg_id, ts = headers["webhook-id"], headers["webhook-timestamp"]',
        '    if abs(time.time() - int(ts)) > 300:',
        '        return False',
        '    key = base64.b64decode(secret.removeprefix("whsec_"))',
        '    want = base64.b64encode(hmac.new(key, f"{msg_id}.{ts}.".encode() + raw, hashlib.sha256).digest()).decode()',
        '    return any(s.startswith("v1,") and hmac.compare_digest(s[3:], want)',
        '               for s in headers["webhook-signature"].split(" "))',
      ].join('\n')
    case 'go':
      return [
        '// raw: the body exactly as it came',
        'func verify(raw []byte, h http.Header, secret string) bool {',
        '\tid, ts := h.Get("webhook-id"), h.Get("webhook-timestamp")',
        '\tsec, err := strconv.ParseInt(ts, 10, 64)',
        '\tif err != nil || math.Abs(float64(time.Now().Unix()-sec)) > 300 {',
        '\t\treturn false',
        '\t}',
        '\tkey, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))',
        '\tif err != nil {',
        '\t\treturn false',
        '\t}',
        '\tm := hmac.New(sha256.New, key)',
        '\tm.Write([]byte(id + "." + ts + "."))',
        '\tm.Write(raw)',
        '\twant := base64.StdEncoding.EncodeToString(m.Sum(nil))',
        '\tfor _, s := range strings.Fields(h.Get("webhook-signature")) {',
        '\t\tif strings.HasPrefix(s, "v1,") && hmac.Equal([]byte(s[3:]), []byte(want)) {',
        '\t\t\treturn true',
        '\t\t}',
        '\t}',
        '\treturn false',
        '}',
      ].join('\n')
    case 'php':
      return [
        '<?php',
        '// $raw: file_get_contents(\'php://input\'), before any json_decode',
        'function verify(string $raw, array $h, string $secret): bool {',
        "    $id = $h['webhook-id']; $ts = $h['webhook-timestamp'];",
        '    if (abs(time() - (int) $ts) > 300) return false;',
        "    $key = base64_decode(preg_replace('/^whsec_/', '', $secret));",
        "    $want = base64_encode(hash_hmac('sha256', \"$id.$ts.$raw\", $key, true));",
        "    foreach (explode(' ', $h['webhook-signature']) as $s) {",
        "        if (str_starts_with($s, 'v1,') && hash_equals($want, substr($s, 3))) return true;",
        '    }',
        '    return false;',
        '}',
      ].join('\n')
  }
}

// postman makes a Postman collection (v2.1) of a spec: a folder a tag, the
// key as {{token}}, a new Idempotency-Key each send ({{$guid}}), the sample
// bodies. tokenRoute (the platform's) saves the token it answers.
export function postman(spec: Spec, name: string, base: string, tokenRoute = ''): Record<string, unknown> {
  const folders = new Map<string, unknown[]>()
  for (const op of opsOf(spec)) {
    const segs = op.path.split('/').filter(Boolean).map(s => s.replace(/^\{(\w+)\}$/, ':$1'))
    const vars = op.params.filter(p => p.in === 'path').map(p => ({ key: p.name, value: pathValue(p.name) }))
    const header = op.params.filter(p => p.in === 'header' && p.name === 'Idempotency-Key').map(() => ({ key: 'Idempotency-Key', value: '{{$guid}}' }))
    const write = op.method !== 'GET' && op.method !== 'DELETE'
    if (write && op.body) header.push({ key: 'Content-Type', value: 'application/json' })
    const request: Record<string, unknown> = {
      method: op.method, header,
      url: { raw: '{{baseUrl}}/' + segs.join('/'), host: ['{{baseUrl}}'], path: segs, ...(vars.length ? { variable: vars } : {}) },
      description: op.summary,
    }
    if (op.open) request.auth = { type: 'noauth' }
    if (write && op.body) request.body = { mode: 'raw', raw: JSON.stringify(exampleOf(op.body), null, 2), options: { raw: { language: 'json' } } }
    const item: Record<string, unknown> = { name: `${op.method} ${op.path}`, request }
    if (tokenRoute && `${op.method} ${op.path}` === tokenRoute) {
      item.event = [{ listen: 'test', script: { type: 'text/javascript', exec: ["pm.collectionVariables.set('token', pm.response.json().access_token)"] } }]
    }
    const tag = op.tag || 'api'
    if (!folders.has(tag)) folders.set(tag, [])
    folders.get(tag)!.push(item)
  }
  return {
    info: { name, description: spec?.info?.description ?? '', schema: 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json' },
    auth: { type: 'bearer', bearer: [{ key: 'token', value: '{{token}}', type: 'string' }] },
    variable: [{ key: 'baseUrl', value: base.replace(/\/$/, '') }, { key: 'token', value: '' }],
    item: folders.size === 1 && folders.has('api') ? folders.get('api') : [...folders].map(([n, items]) => ({ name: n, item: items })),
  }
}
