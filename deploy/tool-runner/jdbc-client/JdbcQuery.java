import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.sql.Connection;
import java.sql.DatabaseMetaData;
import java.sql.Driver;
import java.sql.DriverManager;
import java.sql.ResultSet;
import java.sql.ResultSetMetaData;
import java.sql.SQLException;
import java.sql.SQLFeatureNotSupportedException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.Base64;
import java.util.Enumeration;
import java.util.List;
import java.util.Properties;

/** A dependency-free, bounded JDBC client suitable for the isolated tool runner. */
public final class JdbcQuery {
    private static final int DEFAULT_MAX_ROWS = 100;
    private static final int MAX_ROWS = 10_000;
    private static final int MAX_FILE_BYTES = 1 << 20;
    private static final int MAX_CELL_CHARS = 65_536;

    private JdbcQuery() {}

    private static final class Options {
        String url = env("JDBC_URL");
        String driver = env("JDBC_DRIVER");
        String user = env("JDBC_USER");
        String password = env("JDBC_PASSWORD");
        String query;
        Path queryFile;
        Path userFile;
        Path passwordFile;
        boolean passwordStdin;
        boolean listDrivers;
        int timeoutSeconds = 15;
        int maxRows = DEFAULT_MAX_ROWS;
    }

    public static void main(String[] args) {
        Options options = null;
        try {
            options = parse(args);
            loadBundledDrivers();
            if (options.listDrivers) {
                printDrivers();
                return;
            }
            prepareSecrets(options);
            run(options);
        } catch (IllegalArgumentException e) {
            System.err.println("jdbc-query: " + e.getMessage());
            System.err.println("Use jdbc-query --help for usage.");
            System.exit(2);
        } catch (SQLException e) {
            System.err.println("jdbc-query: JDBC error: " + sanitize(e.getMessage(), options));
            System.exit(3);
        } catch (Exception e) {
            System.err.println("jdbc-query: " + sanitize(e.getMessage(), options));
            System.exit(4);
        }
    }

    private static void loadBundledDrivers() {
        for (String name : List.of(
                "org.postgresql.Driver",
                "org.mariadb.jdbc.Driver",
                "org.sqlite.JDBC",
                "org.h2.Driver")) {
            try {
                Class.forName(name);
            } catch (ClassNotFoundException | LinkageError ignored) {
                // Images may intentionally omit a bundled driver; external
                // drivers are loaded explicitly through --driver.
            }
        }
    }

    private static Options parse(String[] args) {
        Options o = new Options();
        for (int i = 0; i < args.length; i++) {
            switch (args[i]) {
                case "--help", "-h" -> {
                    usage();
                    System.exit(0);
                }
                case "--list-drivers" -> o.listDrivers = true;
                case "--url" -> o.url = value(args, ++i, "--url");
                case "--driver" -> o.driver = value(args, ++i, "--driver");
                case "--user" -> o.user = value(args, ++i, "--user");
                case "--user-file" -> o.userFile = Path.of(value(args, ++i, "--user-file"));
                case "--password-file" -> o.passwordFile = Path.of(value(args, ++i, "--password-file"));
                case "--password-stdin" -> o.passwordStdin = true;
                case "--query", "-q" -> o.query = value(args, ++i, "--query");
                case "--query-file" -> o.queryFile = Path.of(value(args, ++i, "--query-file"));
                case "--timeout" -> o.timeoutSeconds = boundedInt(value(args, ++i, "--timeout"), 1, 300, "timeout");
                case "--max-rows" -> o.maxRows = boundedInt(value(args, ++i, "--max-rows"), 1, MAX_ROWS, "max rows");
                default -> throw new IllegalArgumentException("unknown argument: " + args[i]);
            }
        }
        if (o.listDrivers) {
            return o;
        }
        if (blank(o.url)) {
            throw new IllegalArgumentException("--url or JDBC_URL is required");
        }
        if (o.query != null && o.queryFile != null) {
            throw new IllegalArgumentException("use only one of --query and --query-file");
        }
        int passwordSources = (blank(o.password) ? 0 : 1) + (o.passwordFile == null ? 0 : 1) + (o.passwordStdin ? 1 : 0);
        if (passwordSources > 1) {
            throw new IllegalArgumentException("password must come from exactly one source");
        }
        if (!blank(o.user) && o.userFile != null) {
            throw new IllegalArgumentException("user must come from exactly one source");
        }
        return o;
    }

    private static void prepareSecrets(Options o) throws IOException {
        if (o.userFile != null) {
            o.user = readSecret(o.userFile, "user file");
        }
        if (o.passwordFile != null) {
            o.password = readSecret(o.passwordFile, "password file");
        } else if (o.passwordStdin) {
            byte[] input = System.in.readNBytes(65_537);
            if (input.length > 65_536) {
                throw new IllegalArgumentException("password from stdin exceeds 64 KiB");
            }
            o.password = trimLineEnding(new String(input, StandardCharsets.UTF_8));
        }
        if (o.queryFile != null) {
            o.query = readBounded(o.queryFile, "query file");
        }
    }

    private static void run(Options o) throws Exception {
        if (!blank(o.driver)) {
            Class.forName(o.driver);
        }
        DriverManager.setLoginTimeout(o.timeoutSeconds);
        Properties props = new Properties();
        if (!blank(o.user)) {
            props.setProperty("user", o.user);
        }
        if (o.password != null) {
            props.setProperty("password", o.password);
        }
        String connectionUrl = solidUrl(o.url, o.user, o.password);
        try (Connection connection = props.isEmpty()
                ? DriverManager.getConnection(connectionUrl)
                : DriverManager.getConnection(connectionUrl, props)) {
            DatabaseMetaData metadata = connection.getMetaData();
            if (blank(o.query)) {
                printConnection(metadata);
                return;
            }
            try (Statement statement = connection.createStatement()) {
                statement.setMaxRows(o.maxRows + 1);
                try {
                    statement.setQueryTimeout(o.timeoutSeconds);
                } catch (SQLFeatureNotSupportedException ignored) {
                    // JDBC 2.0 drivers such as solidDB may not implement this hint.
                }
                boolean hasRows = statement.execute(o.query);
                if (hasRows) {
                    try (ResultSet result = statement.getResultSet()) {
                        printRows(metadata, result, o.maxRows);
                    }
                } else {
                    printUpdate(metadata, statement.getUpdateCount());
                }
            }
        }
    }

    private static String solidUrl(String url, String user, String password) {
        if (!url.startsWith("jdbc:solid://") || blank(user)) {
            return url;
        }
        int queryAt = url.indexOf('?');
        String base = queryAt < 0 ? url : url.substring(0, queryAt);
        String suffix = queryAt < 0 ? "" : url.substring(queryAt);
        String authority = base.substring("jdbc:solid://".length());
        if (authority.contains("/")) {
            return url;
        }
        requireSolidSegment(user, "username");
        String secret = password == null ? "" : password;
        requireSolidSegment(secret, "password");
        return base + "/" + user + "/" + secret + suffix;
    }

    private static void requireSolidSegment(String value, String label) {
        if (value.indexOf('/') >= 0 || value.indexOf('?') >= 0 || value.indexOf('#') >= 0) {
            throw new IllegalArgumentException("solidDB " + label + " contains a JDBC URL delimiter");
        }
    }

    private static void printDrivers() throws IOException {
        List<Driver> drivers = new ArrayList<>();
        Enumeration<Driver> values = DriverManager.getDrivers();
        while (values.hasMoreElements()) {
            drivers.add(values.nextElement());
        }
        StringBuilder out = new StringBuilder("{\"drivers\":[");
        for (int i = 0; i < drivers.size(); i++) {
            Driver driver = drivers.get(i);
            if (i > 0) out.append(',');
            out.append("{\"class\":").append(json(driver.getClass().getName()))
                    .append(",\"version\":")
                    .append(json(driver.getMajorVersion() + "." + driver.getMinorVersion()))
                    .append('}');
        }
        out.append("]}");
        System.out.println(out);
    }

    private static void printConnection(DatabaseMetaData metadata) throws SQLException {
        System.out.println("{\"connected\":true,\"database\":" + databaseJson(metadata) + "}");
    }

    private static void printUpdate(DatabaseMetaData metadata, int count) throws SQLException {
        System.out.println("{\"connected\":true,\"database\":" + databaseJson(metadata)
                + ",\"updateCount\":" + count + "}");
    }

    private static void printRows(DatabaseMetaData database, ResultSet result, int maxRows) throws SQLException {
        ResultSetMetaData metadata = result.getMetaData();
        int columns = metadata.getColumnCount();
        StringBuilder out = new StringBuilder("{\"connected\":true,\"database\":")
                .append(databaseJson(database)).append(",\"columns\":[");
        for (int c = 1; c <= columns; c++) {
            if (c > 1) out.append(',');
            out.append(json(metadata.getColumnLabel(c)));
        }
        out.append("],\"rows\":[");
        int rowCount = 0;
        boolean truncated = false;
        while (result.next()) {
            if (rowCount >= maxRows) {
                truncated = true;
                break;
            }
            if (rowCount > 0) out.append(',');
            out.append('[');
            for (int c = 1; c <= columns; c++) {
                if (c > 1) out.append(',');
                Object value = result.getObject(c);
                if (value == null) {
                    out.append("null");
                } else if (value instanceof Number || value instanceof Boolean) {
                    out.append(json(value.toString()));
                } else if (value instanceof byte[] bytes) {
                    out.append(json(limit(Base64.getEncoder().encodeToString(bytes))));
                } else {
                    out.append(json(limit(value.toString())));
                }
            }
            out.append(']');
            rowCount++;
        }
        out.append("],\"rowCount\":").append(rowCount)
                .append(",\"truncated\":").append(truncated).append('}');
        System.out.println(out);
    }

    private static String databaseJson(DatabaseMetaData metadata) throws SQLException {
        return "{\"product\":" + json(metadata.getDatabaseProductName())
                + ",\"version\":" + json(metadata.getDatabaseProductVersion())
                + ",\"driver\":" + json(metadata.getDriverName())
                + ",\"driverVersion\":" + json(metadata.getDriverVersion()) + "}";
    }

    private static String sanitize(String message, Options o) {
        String clean = message == null || message.isBlank() ? "operation failed" : message;
        if (o != null) {
            if (!blank(o.url)) clean = clean.replace(o.url, "[REDACTED_JDBC_URL]");
            if (!blank(o.password)) clean = clean.replace(o.password, "[REDACTED]");
            if (!blank(o.user)) clean = clean.replace(o.user, "[REDACTED_USER]");
        }
        clean = clean.replaceAll("(?i)(password|passwd|pwd)=([^;&\\s]+)", "$1=[REDACTED]");
        return limit(clean.replace('\n', ' ').replace('\r', ' '));
    }

    private static String readSecret(Path path, String label) throws IOException {
        return trimLineEnding(readBounded(path, label));
    }

    private static String readBounded(Path path, String label) throws IOException {
        long size = Files.size(path);
        if (size > MAX_FILE_BYTES) {
            throw new IllegalArgumentException(label + " exceeds 1 MiB");
        }
        return Files.readString(path, StandardCharsets.UTF_8);
    }

    private static String trimLineEnding(String value) {
        if (value.endsWith("\r\n")) return value.substring(0, value.length() - 2);
        if (value.endsWith("\n") || value.endsWith("\r")) return value.substring(0, value.length() - 1);
        return value;
    }

    private static String value(String[] args, int index, String flag) {
        if (index >= args.length) throw new IllegalArgumentException(flag + " requires a value");
        return args[index];
    }

    private static int boundedInt(String raw, int min, int max, String label) {
        try {
            int value = Integer.parseInt(raw);
            if (value < min || value > max) throw new NumberFormatException();
            return value;
        } catch (NumberFormatException e) {
            throw new IllegalArgumentException(label + " must be between " + min + " and " + max);
        }
    }

    private static String env(String key) {
        String value = System.getenv(key);
        return value == null ? "" : value;
    }

    private static boolean blank(String value) {
        return value == null || value.isBlank();
    }

    private static String limit(String value) {
        if (value.length() <= MAX_CELL_CHARS) return value;
        return value.substring(0, MAX_CELL_CHARS) + "...[truncated]";
    }

    private static String json(String value) {
        StringBuilder out = new StringBuilder(value.length() + 16).append('"');
        for (int i = 0; i < value.length(); i++) {
            char c = value.charAt(i);
            switch (c) {
                case '"' -> out.append("\\\"");
                case '\\' -> out.append("\\\\");
                case '\b' -> out.append("\\b");
                case '\f' -> out.append("\\f");
                case '\n' -> out.append("\\n");
                case '\r' -> out.append("\\r");
                case '\t' -> out.append("\\t");
                default -> {
                    if (c < 0x20) out.append(String.format("\\u%04x", (int) c));
                    else out.append(c);
                }
            }
        }
        return out.append('"').toString();
    }

    private static void usage() {
        System.out.println("""
                Usage: jdbc-query --url JDBC_URL [--driver CLASS] [--query SQL | --query-file FILE]
                                  [--user USER | --user-file FILE]
                                  [--password-file FILE | --password-stdin]
                                  [--timeout SECONDS] [--max-rows ROWS]
                       jdbc-query --list-drivers

                JDBC_URL, JDBC_DRIVER, JDBC_USER and JDBC_PASSWORD may be supplied through the
                corresponding environment variables. Passwords should use the environment, a
                protected file, or stdin instead of command-line arguments. With no query, the
                command validates connectivity and prints only database/driver metadata.
                """);
    }
}
