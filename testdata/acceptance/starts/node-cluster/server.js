const cluster = require('cluster');
const http = require('http');
if (cluster.isPrimary) {
  cluster.fork();
  cluster.fork();
  cluster.on('exit', () => cluster.fork());
} else {
  http.createServer((req, res) => { res.end('hello node cluster'); }).listen(8080, '0.0.0.0');
}
