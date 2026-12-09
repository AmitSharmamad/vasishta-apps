import js from "@eslint/js";
import { defineConfig } from "eslint/config";
import ts from "typescript-eslint";

export default defineConfig(
  { files: ["**/*.ts"], extends: [js.configs.recommended, ts.configs.strictTypeChecked] },
  { languageOptions: { parserOptions: { projectService: true } } },
  {
    files: ["tests/**"],
    rules: {
      // node:test gives back a promise that its own runner waits for.
      "@typescript-eslint/no-floating-promises": [
        "error",
        { allowForKnownSafeCalls: [{ from: "package", name: ["test"], package: "node:test" }] },
      ],
    },
  },
);
