const n = (process.argv[2] || '').length
require('http').createServer((q, r) => { r.statusCode = n === 100000 && process.argv[3] === 'end' ? 200 : 500; r.end('LEN ' + n + ' ' + process.argv[3] + '\n') }).listen(8080)
console.log('LISTEN ' + n)
