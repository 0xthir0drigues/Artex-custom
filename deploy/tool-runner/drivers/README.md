# Operator-provided JDBC drivers

Place licensed or proprietary JDBC driver JAR files in this directory before
starting the environment. Compose mounts the directory read-only at
`/opt/security-tools/operator-drivers` in the isolated Kali runner; it is not
mounted into Artex, LiteLLM, or the browser runner.

For IBM solidDB, copy `SolidDriver2.0.jar` from the licensed solidDB
installation. The driver class is `solid.jdbc.SolidDriver`. Driver JAR files are
ignored by Git and excluded from the Docker build context.

Set `ARTEX_TOOL_RUNNER_DRIVERS_DIR` when the drivers must live outside the
repository. Do not store credentials in this directory.
