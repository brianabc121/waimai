const test = require('node:test')
const assert = require('node:assert')
const { problem, workbenchOrigin } = require('./check-url')

test('a release build needs an https address', () => {
  assert.match(problem('release', ''), /not set/)
  assert.match(problem('release', undefined), /not set/)
  assert.match(problem('release', 'http://order.example.com'), /https/)
  assert.match(problem('release', 'order.example.com'), /not an address|https/)
  assert.match(problem('release', 'https://user:pw@order.example.com'), /plain/)
  assert.equal(problem('release', 'https://order.example.com'), '')
  assert.equal(problem('release', 'https://order.example.com/'), '')
  assert.equal(problem('release', '  https://order.example.com  '), '')
  assert.match(problem('release', 'https://order.example.com/work'), /without a path/)
  assert.match(problem('release', 'https://order.example.com?x=1'), /without a path/)
  assert.match(problem('release', 'ftp://order.example.com'), /https/)
})

test('the build opens what the check passed', () => {
  assert.equal(workbenchOrigin(' https://order.example.com/ '), 'https://order.example.com')
  assert.equal(workbenchOrigin('http://10.0.2.2:8080'), 'http://10.0.2.2:8080')
  assert.equal(workbenchOrigin('https://order.example.com/app'), '')
  assert.equal(workbenchOrigin(''), '')
  const load = (v) => {
    process.env.WORKBENCH_URL = v
    delete require.cache[require.resolve('../capacitor.config.js')]
    return require('../capacitor.config.js')
  }
  assert.equal(load(' https://order.example.com/ ').server.url, 'https://order.example.com/work')
  assert.equal(load('http://10.0.2.2:8080').server.cleartext, true)
  assert.equal(load('https://order.example.com/app').server, undefined)
  delete process.env.WORKBENCH_URL
})

test('a debug build may point anywhere', () => {
  assert.equal(problem('debug', ''), '')
  assert.equal(problem('debug', 'http://10.0.2.2:8080'), '')
  assert.match(problem('debug', 'http://10.0.2.2:8080/work'), /without a path/)
})
