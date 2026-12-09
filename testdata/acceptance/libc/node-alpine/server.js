const http = require("node:http");

http.createServer((request, response) => {
  response.writeHead(200, {"Content-Type": "text/plain"});
  response.end("hello node alpine\n");
}).listen(8080, "0.0.0.0");
