import { expect, it } from "vitest";
import { allowedUser, type Env } from "../src/env";

const env = (list: string) => ({ ALLOWED_GITHUB_USERS: list }) as Env;

it("allows users by GitHub ID or login, case-insensitively", () => {
  expect(allowedUser({ githubId: "42", login: "Octo" }, env("42"))).toBe("42");
  expect(allowedUser({ githubId: "42", login: "Octo" }, env(" someone , octo "))).toBe("42");
});

it("refuses everyone else, and everyone when the list is empty", () => {
  expect(allowedUser({ githubId: "42", login: "octo" }, env("7,other"))).toBeUndefined();
  expect(allowedUser({ githubId: "42", login: "octo" }, env(""))).toBeUndefined();
  expect(allowedUser(undefined, env("42"))).toBeUndefined();
  expect(allowedUser({ githubId: "", login: "" }, env(","))).toBeUndefined();
});
