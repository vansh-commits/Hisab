import { CheckCircle2, Clock, MessageCircle, Scale, ShieldCheck } from "lucide-react";
import { btn, Card, PageTitle } from "../components/ui";
import { useMe } from "./app";

// Paid add-on, not built yet: this page only takes the payment request.
// ponytail: activation is manual (screenshot on WhatsApp); wire a payment gateway + feature flag when it's real.
const PRICE = "₹4,999";
const PHONE = "9310062968";

export default function MetalDeposits() {
  const me = useMe();
  const msg = `Hi, I've paid ${PRICE} for Metal Deposits (Customer gold/silver inventory) on Hisab.\nShop: ${me.business?.trade_name ?? ""}\nEmail: ${me.user.email}\nScreenshot attached.`;
  const steps = [
    { en: `Pay ${PRICE} (one-time)`, hi: `${PRICE} का भुगतान करें (एक बार)` },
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
