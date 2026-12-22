import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import test from "node:test";

test("prototype baseline exists", () => {
  assert.equal(existsSync("prototipe/index.html"), true);
});
