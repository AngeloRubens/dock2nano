import com.sun.net.httpserver.HttpServer;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.file.Files;
import java.nio.file.Path;

public class App {
    public static void main(String[] args) throws Exception {
        HttpServer s = HttpServer.create(new InetSocketAddress(8080), 0);
        s.createContext("/", x -> {
            int code = 200;
            String body = "front\n";
            try {
                if (x.getRequestURI().getPath().equals("/later")) {
                    body = Later.page();
                }
            } catch (Throwable t) {
                code = 500;
                body = t.toString() + "\n";
                System.out.println("later failed: " + t);
            }
            byte[] b = body.getBytes();
            x.sendResponseHeaders(code, b.length);
            try (OutputStream o = x.getResponseBody()) {
                o.write(b);
            }
        });
        s.start();
        System.out.println("listening on 8080");
    }
}
