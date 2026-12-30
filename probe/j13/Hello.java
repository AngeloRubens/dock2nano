import java.io.*;
import java.net.*;
public class Hello {
  public static void main(String[] a) throws Exception {
    System.out.println("HELLO " + System.getProperty("java.version") + " " + System.getProperty("os.name"));
    System.out.println("HELLO files " + java.nio.file.Files.exists(java.nio.file.Paths.get("/app")) + " " + java.nio.file.FileSystems.getDefault().provider()); ServerSocket s = new ServerSocket(8080);
    while (true) {
      try (Socket c = s.accept()) {
        c.getInputStream().read(new byte[4096]);
        c.getOutputStream().write("HTTP/1.1 200 OK\r\nContent-Length: 3\r\nConnection: close\r\n\r\nok\n".getBytes());
      } catch (IOException e) { System.out.println(e); }
    }
  }
}
