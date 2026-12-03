import type { ApiErrorBody, InvoiceRow, Page, Settings } from "@hisab/api";
import { useState } from "react";
import { Form, Link, useSearchParams } from "react-router";
import { BillRows } from "../components/bills";
import { btn, Empty, PageTitle } from "../components/ui";
import { api } from "../lib/api";
import type { Route } from "./+types/app.bills";

export async function clientLoader({ request }: Route.ClientLoaderArgs) {
  const q = new URL(request.url).searchParams;
  const p = new URLSearchParams();
  for (const k of ["q", "status", "from", "to", "cursor", "party_id"]) if (q.get(k)) p.set(k, q.get(k)!);
  const [page, settings] = await Promise.all([api<Page<InvoiceRow>>(`/invoices?${p}`), api<Settings>("/settings").catch(() => ({ copies: [] as string[] }))]);
  return { page, copies: settings.copies };
}

export default function Bills({ loaderData: { page, copies } }: Route.ComponentProps) {
  const [params, setParams] = useSearchParams();
  const input = "min-h-12 rounded-xl border border-gold-400/60 bg-white px-3";
  const today = new Date().toLocaleDateString("en-CA");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  // Fetch instead of navigating, so a "no bills" error shows here, not as raw JSON in a new tab.
  async function download(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const q = new URLSearchParams(new FormData(e.currentTarget) as unknown as Record<string, string>);
    setBusy(true);
    setErr(null);
    try {
      const res = await fetch(`/api/invoices/pdf?${q}`);
      if (!res.ok) {
        const e = (await res.json().catch(() => null) as ApiErrorBody | null)?.error;
        setErr(e?.fields?.from ?? e?.fields?.copy ?? e?.message ?? "Couldn't make the PDF. Try again.");
        return;
      }
      const a = document.createElement("a");
      a.href = URL.createObjectURL(await res.blob());
      a.download = `Bills ${q.get("from")} to ${q.get("to")}.pdf`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
    } catch {
      setErr("Couldn't reach the server. Check your connection and try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <PageTitle title="Bills" action={<Link to="/app/bills/new" className={btn.primary}>+ New bill</Link>} />
      <div className="mb-3 flex flex-wrap gap-2" role="tablist">
        {[["", "All"], ["issued", "Issued"], ["draft", "Drafts"], ["cancelled", "Cancelled"]].map(([v, l]) => {
          const on = (params.get("status") ?? "") === v;
          return (
            <button key={v} role="tab" aria-selected={on}
              className={`rounded-full border px-4 py-2 text-sm ${on ? "border-gold-600 bg-gold-600 text-white" : "border-gold-400 bg-white"}`}
              onClick={() => { const p = new URLSearchParams(params); p.delete("cursor"); if (v) p.set("status", v!); else p.delete("status"); setParams(p); }}>
              {l}
            </button>
          );
        })}
      </div>
      <Form className="mb-4 grid grid-cols-2 gap-2 sm:grid-cols-4" method="get">
        <input type="hidden" name="status" value={params.get("status") ?? ""} />
        <input name="q" placeholder="Search name or bill no" defaultValue={params.get("q") ?? ""} className={`${input} col-span-2`} />
        <input type="date" name="from" defaultValue={params.get("from") ?? ""} className={input} aria-label="From date" />
        <input type="date" name="to" defaultValue={params.get("to") ?? ""} className={input} aria-label="To date" />
        <button className={`${btn.ghost} col-span-2 sm:col-span-4`}>Search</button>
      </Form>
      <details className="mb-4 rounded-xl border border-gold-400/60 bg-white p-3">
        <summary className="cursor-pointer font-medium">Download bills as one PDF</summary>
        <form method="get" action="/api/invoices/pdf" onSubmit={download} className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
          <input type="date" name="from" required defaultValue={params.get("from") || today.slice(0, 8) + "01"} className={input} aria-label="Download from date" />
          <input type="date" name="to" required defaultValue={params.get("to") || today} className={input} aria-label="Download to date" />
          <fieldset className="col-span-2 flex flex-wrap items-center gap-3">
            <legend className="sr-only">Copies to print</legend>
            {copies.map((c) => (
              <label key={c} className="flex min-h-12 items-center gap-2">
                <input type="checkbox" name="copy" value={c} defaultChecked className="size-5" /> {c} copy
              </label>
            ))}
          </fieldset>
          <p className="col-span-2 text-sm text-ink/60 sm:col-span-3">Issued and cancelled bills in the range; drafts are left out. Nothing ticked = each bill's usual copies.</p>
          <button className={`${btn.primary} col-span-2 sm:col-span-1`} disabled={busy}>{busy ? "Preparing…" : "Download PDF"}</button>
          {err && <p role="alert" className="col-span-2 text-sm text-red-700 sm:col-span-4">{err}</p>}
        </form>
      </details>
      {page.items.length ? <BillRows rows={page.items} /> : <Empty>No bills match.</Empty>}
      <div className="mt-4 flex justify-between">
        {params.get("cursor") ? (
          <button className="text-gold-600 underline" onClick={() => { params.delete("cursor"); setParams(params); }}>← Newest</button>
        ) : <span />}
        {page.next_cursor && (
          <button className="text-gold-600 underline" onClick={() => { params.set("cursor", page.next_cursor!); setParams(params); }}>Older →</button>
        )}
      </div>
    </>
  );
}
