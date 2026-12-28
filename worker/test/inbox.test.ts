import { exports } from "cloudflare:workers";
import { describe, expect, it } from "vitest";

const BASE = "https://inbox.example.test";
const call = (path: string, init?: RequestInit) => exports.default.fetch(new Request(BASE + path, init));
const pending = async () => (await call("/api/pending")).json<Record<string, unknown>[]>();
const json = (method: string, body: unknown): RequestInit => ({
	method,
	headers: { "Content-Type": "application/json" },
	body: typeof body === "string" ? body : JSON.stringify(body),
});

const snapshot = {
	categories: [
		{ id: 1, name: "Spesa", applies_to: "expense" },
		{ id: 2, name: "Freelance", applies_to: "income" },
		{ id: 3, name: "Regalo", applies_to: "both" },
	],
	payers: ["Anna", "Entrambi"],
};
const putSnapshot = (body: unknown = snapshot) => call("/api/snapshot", json("PUT", body));
const options = async (kind: string) =>
	[...(await (await call(`/?kind=${kind}`)).text()).matchAll(/<option[^>]*>([^<]*)<\/option>/g)].map((m) => m[1]);

describe("PUT /api/snapshot", () => {
	it("answers 200 with nothing dropped and the page offers the Categories of the chosen side", async () => {
		const res = await putSnapshot();
		expect(res.status).toBe(200);
		expect(await res.json()).toEqual({ dropped: { categories: [], payers: [] } });
		expect(await options("expense")).toEqual(["Scegli…", "Spesa", "Regalo", "Scegli…", "Anna", "Entrambi"]);
		expect(await options("income")).toEqual(["Scegli…", "Freelance", "Regalo"]);
	});
});

const form = (path: string, fields: Record<string, string>, headers: Record<string, string> = {}) =>
	call(path, { method: "POST", body: new URLSearchParams(fields), headers, redirect: "manual" });
const expense = { kind: "expense", date: "2026-03-05", amount: "12,50", category_id: "1", payer: "Anna", store: "Coop", note: "latte" };
const income = { kind: "income", date: "2026-03-06", amount: "1000", category_id: "2", payer: "Zia", note: "" };

describe("logging and GET /api/pending", () => {
	it("returns the spec's shape for an Expense and an Income, each with its own UUID", async () => {
		await putSnapshot();
		const res = await form("/log", expense);
		expect(res.status).toBe(303);
		await form("/log", { ...income, store: "ignored" });

		const entries = await pending();
		const stamp = { uuid: expect.stringMatching(/^[0-9a-f-]{36}$/), created_at: expect.stringMatching(/^\d{4}-\d\d-\d\dT/) };
		expect(entries).toEqual([
			{ ...stamp, kind: "expense", amount_cents: 1250, category_id: 1, date: "2026-03-05", store: "Coop", payer: "Anna", note: "latte" },
			{ ...stamp, kind: "income", amount_cents: 100000, category_id: 2, date: "2026-03-06", store: "", payer: "Zia", note: "" },
		]);
		expect(entries[0].uuid).not.toBe(entries[1].uuid);
	});

	it.each([
		["12.5", 1250],
		["0,01", 1],
		[" 7 ", 700],
		["19,99", 1999],
	])("reads the amount %j as %i cents", async (amount, cents) => {
		await putSnapshot();
		await form("/log", { ...expense, amount });
		expect((await pending())[0].amount_cents).toBe(cents);
	});

	it.each<[string, Record<string, string>]>([
		["no payer on an Expense", { ...expense, payer: "  " }],
		["a payer outside the Payers list", { ...expense, payer: "Zia" }],
		["no payer on an Income", { ...income, payer: "" }],
		["zero amount", { ...expense, amount: "0" }],
		["negative amount", { ...expense, amount: "-3" }],
		["three decimals", { ...expense, amount: "1,234" }],
		["a day that does not exist", { ...expense, date: "2026-02-30" }],
		["a date in another layout", { ...expense, date: "05/03/2026" }],
		["an unknown kind", { ...expense, kind: "transfer" }],
		["an unknown Category", { ...expense, category_id: "99" }],
		["an Income Category on an Expense", { ...expense, category_id: "2" }],
		["an over-long store", { ...expense, store: "x".repeat(101) }],
		["an over-long note", { ...expense, note: "x".repeat(501) }],
		["an over-long Income payer", { ...income, payer: "x".repeat(101) }],
	])("refuses %s", async (_, fields) => {
		await putSnapshot();
		const res = await form("/log", fields);
		expect(res.status).toBe(400);
		expect(await res.text()).toContain('role="alert"');
		expect(await pending()).toEqual([]);
	});

	it("keeps what was typed when refusing, and escapes it", async () => {
		await putSnapshot();
		const body = await (await form("/log", { ...expense, amount: "boh", store: `"><script>x</script>` })).text();
		expect(body).toContain('value="boh"');
		expect(body).not.toContain("<script>");
		expect(body).toContain('<option value="1" selected>');
	});

	it("refuses a post from another site", async () => {
		await putSnapshot();
		expect((await form("/log", expense, { Origin: "https://evil.example" })).status).toBe(403);
		expect((await form("/log", expense, { Origin: BASE })).status).toBe(303);
		expect(await pending()).toHaveLength(1);
	});
});

describe("the page", () => {
	it("says it is emergency mode, what happens to entries, and links back to the Pi", async () => {
		const body = await (await call("/")).text();
		expect(body).toContain("<h1>Inbox di emergenza</h1>");
		expect(body).toContain("modalità emergenza");
		expect(body).toContain("importa");
		expect(body).toContain('href="https://pi.example.test/"');
	});

	it("lists waiting entries, escaped, and deleting one removes it everywhere", async () => {
		await putSnapshot();
		await form("/log", { ...expense, store: "<b>Coop</b>" });
		await form("/log", income);
		const [first, second] = await pending();

		let body = await (await call("/")).text();
		expect(body).toContain("&#60;b&#62;Coop");
		expect(body).not.toContain("<b>Coop");
		for (const shown of ["05/03/2026", "12,50", "Spesa", "1000,00", "Zia"]) expect(body).toContain(shown);
		expect(body).toContain(`value="${first.uuid}"`);

		expect((await form("/delete", { uuid: String(first.uuid) })).status).toBe(303);
		body = await (await call("/")).text();
		expect(body).not.toContain("Coop");
		expect(await pending()).toEqual([second]);
	});
});

describe("POST /api/delete", () => {
	it("deletes by UUID, ignores unknown ones and answers 204", async () => {
		await putSnapshot();
		await form("/log", expense);
		await form("/log", income);
		const [first, second] = await pending();
		const res = await call("/api/delete", json("POST", { uuids: [first.uuid, "nope"] }));
		expect(res.status).toBe(204);
		expect(await pending()).toEqual([second]);
		expect((await call("/api/delete", json("POST", { uuids: [] }))).status).toBe(204);
	});

	it("takes more UUIDs than one SQL statement can bind", async () => {
		await putSnapshot();
		await form("/log", expense);
		const [first] = await pending();
		const uuids = [...Array.from({ length: 500 }, () => crypto.randomUUID()), first.uuid];
		expect((await call("/api/delete", json("POST", { uuids }))).status).toBe(204);
		expect(await pending()).toEqual([]);
	});

	it.each(["not json", "null", "{}", '{"uuids":"a"}', '{"uuids":[1]}'])("answers 400 to %j", async (body) => {
		expect((await call("/api/delete", json("POST", body))).status).toBe(400);
	});
});

describe("PUT /api/snapshot validation", () => {
	it("replaces both lists rather than merging", async () => {
		await putSnapshot();
		await putSnapshot({ categories: [{ id: 9, name: "Casa", applies_to: "expense" }], payers: ["Bea"] });
		expect(await options("expense")).toEqual(["Scegli…", "Casa", "Scegli…", "Bea"]);
		expect(await options("income")).toEqual(["Scegli…"]);
	});

	it.each<unknown>([
		"not json",
		null,
		{ categories: [] },
		{ categories: [{ id: 1.5, name: "a", applies_to: "both" }], payers: [] },
		{ categories: [{ id: 1, name: "", applies_to: "both" }], payers: [] },
		{ categories: [{ id: 1, name: "a", applies_to: "other" }], payers: [] },
		{ categories: [null], payers: [] },
		{ categories: [], payers: [""] },
		{ categories: [], payers: [3] },
	])("answers 400 to %j and keeps the old lists", async (body) => {
		await putSnapshot();
		expect((await putSnapshot(body)).status).toBe(400);
		expect(await options("income")).toEqual(["Scegli…", "Freelance", "Regalo"]);
	});
});

describe("PUT /api/snapshot with over-long names", () => {
	it("drops only the Categories and Payers over 100 characters, stores the rest and says what it dropped", async () => {
		const long = "x".repeat(101);
		const res = await putSnapshot({
			categories: [...snapshot.categories, { id: 7, name: long, applies_to: "expense" }],
			payers: [...snapshot.payers, long],
		});
		expect(res.status).toBe(200);
		expect(await res.json()).toEqual({ dropped: { categories: [7], payers: [long] } });
		expect(await options("expense")).toEqual(["Scegli…", "Spesa", "Regalo", "Scegli…", "Anna", "Entrambi"]);
	});

	it("counts characters, not UTF-16 code units", async () => {
		const emoji = "🍕".repeat(100); // 200 code units, 100 characters
		const res = await putSnapshot({ categories: [{ id: 1, name: emoji, applies_to: "both" }], payers: [emoji] });
		expect(await res.json()).toEqual({ dropped: { categories: [], payers: [] } });
		expect(await options("income")).toEqual(["Scegli…", emoji]);
	});
});
