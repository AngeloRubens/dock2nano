import java.nio.file.Files;
import java.nio.file.Path;

class Later {
    static String page() throws Exception {
        return Files.readString(Path.of("/app/data/later.txt"));
    }
}
