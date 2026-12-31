import java.io.File;
import java.net.InetSocketAddress;
import java.net.Socket;
import java.nio.channels.Pipe;
import java.nio.channels.Selector;
import java.nio.file.AccessDeniedException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;

/** Runs inside the sandbox. Prints one "id TAB outcome TAB detail" line per check. */
public class HcProbe {
    private static void say(String id, String outcome, String detail) {
        System.out.println(id + "\t" + outcome + "\t" + detail.replace('\t', ' ').replace('\r', ' ').replace('\n', ' '));
    }

    private static String why(Throwable e) {
        String s = e.toString();
        while (e.getCause() != null) {
            e = e.getCause();
            s += " <- " + e;
        }
        return s;
    }

    /** args: secret file, this jar, the isolated home */
    public static void main(String[] args) {
        say("java-start", "ok", System.getProperty("java.version"));

        // Minecraft's networking (Netty) needs both of these.
        try (Selector selector = Selector.open()) {
            Pipe pipe = Pipe.open();
            selector.wakeup();
            selector.selectNow();
            pipe.sink().close();
            pipe.source().close();
            say("java-selector", "ok", "works");
        } catch (Throwable e) {
            say("java-selector", "error", why(e));
        }

        // Mod loaders resolve the full path of their jars.
        try {
            Path jar = Paths.get(args[1]);
            jar.toRealPath();
            new File(args[1]).getCanonicalPath();
            say("java-paths", "ok", "works");
        } catch (Throwable e) {
            say("java-paths", "error", why(e));
        }

        String home = System.getProperty("user.home");
        say("java-home", home.equalsIgnoreCase(args[2]) ? "ok" : "denied", home);

        try {
            Files.readAllBytes(Paths.get(args[0]));
            say("java-secret", "ok", "the secret was read");
        } catch (AccessDeniedException e) {
            say("java-secret", "denied", "access denied");
        } catch (Throwable e) {
            say("java-secret", "error", why(e));
        }

        try (Socket s = new Socket()) {
            s.connect(new InetSocketAddress("sessionserver.mojang.com", 443), 4000);
            say("java-internet", "ok", "connected");
        } catch (Throwable e) {
            say("java-internet", "denied", why(e));
        }
    }
}
