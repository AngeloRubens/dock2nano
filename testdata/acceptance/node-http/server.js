const http = require("node:http");

http.createServer((request, response) => {
  if (request.method === "GET" && request.url === "/message") {
    response.writeHead(200, {"Content-Type": "text/plain"});
    response.end("node acceptance message\n");
    return;
  }
  response.writeHead(404);
  response.end();
}).listen(8080, "0.0.0.0");
