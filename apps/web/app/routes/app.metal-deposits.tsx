import type { MetalBalanceRow, PartyBalance } from "@hisab/api";
import { CheckCircle2, Clock, MessageCircle, Scale, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { Link, useRevalidator } from "react-router";
import { grams, METALS, MetalForm } from "../components/metal";
import { btn, Button, Card, Empty, PageTitle } from "../components/ui";
import { api } from "../lib/api";
import type { Route } from "./+types/app.metal-deposits";
import { readOnly, useMe } from "./app";

export async function clientLoader() {
  const me = await api<{ business: { metal_deposits: boolean } | null }>("/me");
  if (!me.business?.metal_deposits) return null;
  const [b, p] = await Promise.all([api<{ items: MetalBalanceRow[] }>("/metal/balances"), api<{ items: PartyBalance[] }>("/parties/balances")]);
  return { balances: b.items, parties: p.items };
}

export default function MetalDeposits({ loaderData }: Route.ComponentProps) {
  return loaderData ? <MetalHome d={loaderData} /> : <PayPage />;
}

// MetalHome: who holds how much pure metal, and receiving new metal.
function MetalHome({ d }: { d: { balances: MetalBalanceRow[]; parties: PartyBalance[] } }) {
  const me = useMe();
  const { revalidate } = useRevalidator();
  const [open, setOpen] = useState(false);
  const rows = new Map<string, { name: string; mg: Record<string, number> }>();
  for (const b of d.balances) {
    const r = rows.get(b.party_id) ?? { name: b.name, mg: {} };
    r.mg[b.metal] = b.pure_mg;
    rows.set(b.party_id, r);
  }
  return (
    <>
      <PageTitle title="Metal deposits · धातु जमा" action={!readOnly(me) && <Button onClick={() => setOpen(!open)}>{open ? "Close" : "+ Receive metal · धातु जमा करें"}</Button>} />
      <p className="mb-4 text-sm text-ink/70">Pure metal held in each customer's name. Use it on a bill with “Deduct from customer's metal”.<br />हर ग्राहक के नाम पर जमा शुद्ध धातु। बिल में “ग्राहक की जमा धातु से घटाएँ” चुनें।</p>
      {open && <Card className="mb-4"><MetalForm kind="deposit" parties={d.parties} done={() => { setOpen(false); revalidate(); }} /></Card>}
      {rows.size ? (
        <div className="overflow-x-auto rounded-2xl border border-gold-400/40 bg-white">
          <table className="money w-full text-sm">
            <thead className="bg-gold-100 text-left">
              <tr><th className="px-3 py-2">Customer · ग्राहक</th>{METALS.map((m) => <th key={m.value} className="px-3 text-right">Pure {m.label} (g)</th>)}</tr>
            </thead>
            <tbody>
              {[...rows].map(([id, r]) => (
                <tr key={id} className="border-t border-gold-400/30">
                  <td className="px-3 py-2"><Link to={`/app/customers/${id}`} className="text-gold-600 underline">{r.name}</Link></td>
                  {METALS.map((m) => <td key={m.value} className="px-3 text-right">{r.mg[m.value] ? grams(r.mg[m.value]!) : "—"}</td>)}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty>No metal received yet · अभी कोई धातु जमा नहीं</Empty>
      )}
    </>
  );
}

// PayPage: shops without the add-on pay, send the screenshot, and the admin switches it on.
const PRICE = "₹4,999";
const PHONE = "9310062968";
const UPI = "9310062968@ptsbi";
const BANK = [
  ["Account holder · खाताधारक", "VANSH MALHOTRA"],
  ["Account no. · खाता संख्या", "50100822970098"],
  ["IFSC", "HDFC0002445"],
  ["Branch · शाखा", "NIT II"],
  ["Type · प्रकार", "Savings Account"],
];

function PayPage() {
  const me = useMe();
  const msg = `Hi, I've paid ${PRICE} for Metal Deposits (Customer gold/silver inventory) on Hisab.\nShop: ${me.business?.trade_name ?? ""}\nEmail: ${me.user.email}\nScreenshot attached.`;
  const steps = [
    { en: `Pay ${PRICE} (one-time) by UPI or bank transfer`, hi: `${PRICE} का भुगतान UPI या बैंक ट्रांसफ़र से करें (एक बार)` },
    { en: `Send the payment screenshot on WhatsApp to ${PHONE}`, hi: `भुगतान का स्क्रीनशॉट WhatsApp पर ${PHONE} पर भेजें` },
    { en: "Feature turns on within 48 hours of payment confirmation", hi: "भुगतान की पुष्टि के 48 घंटे के अंदर सुविधा चालू हो जाएगी" },
  ];
  return (
    <>
      <PageTitle title="Metal deposits · ग्राहक का धातु जमा" />
      <p className="mb-4 text-sm text-ink/70">
        Receive a customer's gold or silver and keep it as inventory in their name — weight, purity and a receipt, all in their khata.
        <br />
        ग्राहक का सोना या चाँदी उनके नाम पर जमा रखें — वज़न, शुद्धता और रसीद, सब उनके खाते में।
      </p>

      <Card className="mb-4">
        <ul className="grid gap-3 sm:grid-cols-3">
          {[
            { icon: Scale, en: "Weight & purity per customer", hi: "हर ग्राहक का वज़न और शुद्धता" },
            { icon: ShieldCheck, en: "Deposit receipt to share", hi: "जमा रसीद भेजें" },
            { icon: CheckCircle2, en: "Return or adjust in a bill", hi: "वापसी या बिल में समायोजन" },
          ].map((f) => (
            <li key={f.en} className="flex gap-2">
              <f.icon aria-hidden className="mt-0.5 size-5 shrink-0 text-gold-600" />
              <span className="text-sm">{f.en}<br /><span className="text-ink/60">{f.hi}</span></span>
            </li>
          ))}
        </ul>
      </Card>

      <Card className="border-gold-600">
        <div className="mb-3 flex items-baseline justify-between gap-2">
          <h2 className="font-semibold">Activate · चालू करें</h2>
          <span className="money text-2xl font-semibold text-gold-600">{PRICE}</span>
        </div>
        <ol className="mb-4 space-y-3">
          {steps.map((s, i) => (
            <li key={i} className="flex gap-3">
              <span className="grid size-7 shrink-0 place-items-center rounded-full bg-gold-100 text-sm font-semibold text-gold-600">{i + 1}</span>
              <span className="text-sm">{s.en}<br /><span className="text-ink/60">{s.hi}</span></span>
            </li>
          ))}
        </ol>
        <div className="mb-4 grid gap-4 sm:grid-cols-[220px_1fr] sm:items-start">
          {/* The real payment QR: never regenerate or restyle it. */}
          <img src="/upi-qr.jpg" alt={`UPI QR · ${UPI}`} width={788} height={1280} className="mx-auto w-full max-w-[220px] rounded-xl border border-gold-400/40" />
          <div className="text-sm">
            <p className="mb-1 font-semibold">Scan with any UPI app · किसी भी UPI ऐप से स्कैन करें</p>
            <p className="mb-3 font-mono">UPI: {UPI}</p>
            <p className="mb-1 font-semibold">Or bank transfer · या बैंक ट्रांसफ़र</p>
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
              {BANK.map(([k, v]) => (
                <div key={k} className="contents">
                  <dt className="text-ink/60">{k}</dt>
                  <dd className="font-mono select-all">{v}</dd>
                </div>
              ))}
            </dl>
          </div>
        </div>
        <a className={btn.primary} href={`https://wa.me/91${PHONE}?text=${encodeURIComponent(msg)}`} target="_blank" rel="noreferrer">
          <MessageCircle aria-hidden className="size-4" /> Send screenshot on WhatsApp · स्क्रीनशॉट भेजें
        </a>
        <p className="mt-3 flex items-center gap-1.5 text-xs text-ink/60">
          <Clock aria-hidden className="size-3.5" /> Activated within 48 hours of payment confirmation · भुगतान पुष्टि के 48 घंटे में चालू
        </p>
      </Card>
    </>
  );
}
