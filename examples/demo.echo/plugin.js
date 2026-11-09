const readline = require('readline')

const rl = readline.createInterface({ input: process.stdin, terminal: false })

let config = {}

function send(obj) {
  process.stdout.write(JSON.stringify(obj) + '\n')
}

function log(msg) {
  process.stderr.write(`[demo.echo] ${msg}\n`)
}

rl.on('line', (line) => {
  let msg
  try {
    msg = JSON.parse(line)
  } catch {
    return
  }
  if (!msg || typeof msg.id !== 'number') return

  if (msg.method === 'initialize') {
    config = (msg.params && msg.params.config) || {}
    send({ id: msg.id, result: { ok: true } })
    return
  }

  if (msg.method === 'command.invoke') {
    const name = msg.params && msg.params.name
    const text = (msg.params && msg.params.args && msg.params.args.text) || ''
    const prefix = config.prefix || '回声'
    if (name === 'echo') {
      send({ id: msg.id, result: { text: text ? `${prefix}：${text}` : `${prefix}：你什么都没说`, speak: false } })
      return
    }
    if (name === 'time') {
      send({ id: msg.id, result: { text: `现在时间：${new Date().toLocaleString('zh-CN')}`, speak: false } })
      return
    }
    send({ id: msg.id, error: `未知命令：${name}` })
    return
  }

  if (msg.method === 'event') {
    const eventName = msg.params && msg.params.name
    const payload = (msg.params && msg.params.payload) || {}
    if (eventName === 'chat.before_send' && typeof payload.text === 'string') {
      log(`before_send: ${payload.text}`)
      send({ id: msg.id, result: { text: `${payload.text} ［插件］` } })
      return
    }
    log(`event: ${eventName}`)
    send({ id: msg.id, result: { ok: true } })
    return
  }

  send({ id: msg.id, error: `未知方法：${msg.method}` })
})

process.on('SIGTERM', () => process.exit(0))
process.on('disconnect', () => process.exit(0))