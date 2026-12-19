"use client";

import { useEffect, useState } from "react";
import { isAxiosError } from "axios";
import api from "@/lib/api";

type Plan = {
  enabled: boolean;
  complimentary: boolean;
  plan: "free" | "premium";
  status: string;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
};

export default function Subscription() {
  const [plan, setPlan] = useState<Plan>();
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    const returning =
      new URLSearchParams(location.search).get("checkout") === "success";
    let timer: ReturnType<typeof setTimeout>;
    async function refresh(attempt: number) {
      try {
        const { data } = await api.get<Plan>("/me/subscription", {
          signal: controller.signal,
        });
        if (controller.signal.aborted) return;
        setPlan(data);
        if (returning && data.enabled && data.plan !== "premium") {
          setPending(true);
          if (attempt < 5) {
            timer = setTimeout(() => refresh(attempt + 1), 2500);
          } else {
            setMessage(
              "契約の反映に時間がかかっています。少し待ってから設定画面を開き直してください。",
            );
          }
        } else if (returning) {
          setPending(false);
          history.replaceState(history.state, "", location.pathname);
        }
      } catch {
        if (!controller.signal.aborted)
          setMessage("契約情報を取得できませんでした。");
      }
    }
    void refresh(0);
    return () => {
      controller.abort();
      clearTimeout(timer);
    };
  }, []);

  if (!plan) return message ? <p role="alert">{message}</p> : null;
  if (!plan.enabled && !plan.complimentary) return null;
  const manage = !["none", "canceled", "incomplete_expired"].includes(
    plan.status,
  );
  const premium = plan.plan === "premium";
  const end =
    plan.current_period_end &&
    new Date(plan.current_period_end).toLocaleDateString("ja-JP");

  const benefitMessage = plan.complimentary
    ? manage
      ? "無料特典が付与されています。既存の契約と請求は継続します。Stripe で契約内容をご確認ください。"
      : "管理者から無料特典が付与されています。"
    : "";

  async function openStripe() {
    setBusy(true);
    setMessage("");
    try {
      const { data } = await api.post<{ url: string }>(
        manage ? "/subscriptions/portal" : "/subscriptions/checkout",
      );
      window.location.assign(data.url);
    } catch (error) {
      setMessage(
        isAxiosError(error) && error.response?.status === 409
          ? "すでに契約があります。設定画面を開き直してください。"
          : "Stripe に接続できませんでした。時間をおいてもう一度お試しください。",
      );
      setBusy(false);
    }
  }

  return (
    <section className="card flex flex-col gap-4 border border-gray-200 bg-white sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h2 className="text-xl font-semibold text-gray-800">
          {premium ? "Premium" : "無料プラン"}
        </h2>
        <p className="mt-2 text-sm leading-6 text-gray-600" role="status">
          {message ||
            benefitMessage ||
            (pending
              ? "契約状況を確認しています…"
              : premium && end
                ? plan.cancel_at_period_end
                  ? end + " に終了予定"
                  : "現在の契約期間は " + end + " までです。"
                : manage
                  ? "Stripe でお支払い状況をご確認ください。"
                  : "Premium の月額料金は、Stripe の申込画面で確認できます。")}
        </p>
      </div>
      {!pending && plan.enabled && (!plan.complimentary || manage) && (
        <button
          type="button"
          disabled={busy}
          onClick={openStripe}
          className="shrink-0 rounded-lg border border-primary-600 px-5 py-3 text-sm font-semibold text-primary-700 hover:bg-primary-50 disabled:opacity-50"
        >
          {busy
            ? "接続中…"
            : manage
              ? "契約を管理する"
              : "Premium の料金を見る"}
        </button>
      )}
    </section>
  );
}
