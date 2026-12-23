#pragma once

// Runs one isolated synchronous click/render. The caller frees both results.
// Source is code, JSON is always data. The bridge is a bundled function.
char *orbi_run(const char *source, const char *bridge, const char *json, char **error);
