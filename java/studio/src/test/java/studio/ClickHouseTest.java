package studio;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import com.sun.net.httpserver.HttpServer;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;
import org.junit.jupiter.api.Test;

class ClickHouseTest {
    @Test
    void tellsRefusedFromUnanswered() throws Exception {
        AtomicInteger requests = new AtomicInteger();
        StringBuilder seen = new StringBuilder();
        HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/", exchange -> {
            String body = new String(exchange.getRequestBody().readAllBytes(), StandardCharsets.UTF_8);
            seen.append(URLDecoder.decode(exchange.getRequestURI().getRawQuery(), StandardCharsets.UTF_8)).append('|').append(body);
            switch (requests.incrementAndGet()) {
                case 1 -> exchange.sendResponseHeaders(200, -1);
                case 2 -> {
                    byte[] error = "Code: 252. Too many parts\n".getBytes(StandardCharsets.UTF_8);
                    exchange.sendResponseHeaders(500, error.length);
                    exchange.getResponseBody().write(error);
                }
                default -> { } // hang up without an answer
            }
            exchange.close();
        });
        server.start();
        try {
            ClickHouse db = new ClickHouse("http://127.0.0.1:" + server.getAddress().getPort(), "studio");
            db.insert("t", List.of("{\"a\":1}", "{\"a\":2}"), Map.of("async_insert", "0"));
            assertTrue(seen.toString().contains("async_insert=0&database=studio"), seen.toString());
            assertTrue(seen.toString().contains("query=INSERT INTO t FORMAT JSONEachRow|{\"a\":1}\n{\"a\":2}"), seen.toString());

            var refused = assertThrows(ClickHouse.RefusedException.class, () -> db.insert("t", List.of("{}"), Map.of()));
            assertEquals("Code: 252. Too many parts", refused.getMessage());

            var unanswered = assertThrows(IOException.class, () -> db.insert("t", List.of("{}"), Map.of()));
            assertTrue(!(unanswered instanceof ClickHouse.RefusedException));
            assertEquals(3, requests.get(), "the client must not repeat an INSERT on its own");
        } finally {
            server.stop(0);
        }
    }
}
