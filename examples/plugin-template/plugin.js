const readline = require('readline')
const rl = readline.createInterface({ input: process.stdin, terminal: false })

let config = {}

function send(obj) {
  process.stdout.write(JSON.stringify(obj) + '\n')
}

function log(msg) {
  process.stderr.write(`[template] ${msg}\n`)
}

rl.on('line', (line) => {
  let msg
  try {
    msg = JSON.parse(line)
  } catch {
    return
  }
  if (!msg || typeof msg.id !== 'number') return

  // 握手：保存配置，返回成功
  if (msg.method === 'initialize') {
    config = (msg.params && msg.params.config) || {}
    log(`initialized, greeting=${config.greeting}`)
    send({ id: msg.id, result: { ok: true } })
    return
  }

  // 命令调用
  if (msg.method === 'command.invoke') {
    const name = msg.params && msg.params.name
    const text = (msg.params && msg.params.args && msg.params.args.text) || ''
    const greeting = config.greeting || '你好'
    const speak = config.autoSpeak === 'true'

    if (name === 'greet') {
      send({
        id: msg.id,
        result: { text: text ? `${greeting}，${text}！` : `${greeting}，世界！`, speak }
      })
      return
    }

    send({ id: msg.id, error: `未知命令：${name}` })
    return
  }

  // 事件
  if (msg.method === 'event') {
    const eventName = msg.params && msg.params.name
    const payload = (msg.params && msg.params.payload) || {}

    if (eventName === 'chat.before_send' && typeof payload.text === 'string') {
      // 示例：在消息前加标记（删除此段即可原样透传）
      log(`before_send: ${payload.text}`)
      send({ id: msg.id, result: { text: payload.text } })
      return
    }

    if (eventName === 'chat.reply') {
      log(`reply: ${payload.text ? payload.text.slice(0, 50) : ''}`)
    }

    if (eventName === 'app.startup') {
      log('app started')
    }

    send({ id: msg.id, result: { ok: true } })
    return
  }

  send({ id: msg.id, error: `未知方法：${msg.method}` })
})

process.on('SIGTERM', () => process.exit(0))
process.on('disconnect', () => process.exit(0))