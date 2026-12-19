"use client";

import { useEffect, useState } from "react";
import api from "@/lib/api";

export default function PlanAds() {
  const [showAds, setShowAds] = useState(false);

  useEffect(() => {
    // Checkout can redirect before Stripe delivers the subscription webhook.
    if (
      location.pathname === "/settings" &&
      new URLSearchParams(location.search).get("checkout") === "success"
    ) {
      return;
    }

    const controller = new AbortController();
    api
      .get<{ plan: string }>("/me/subscription", { signal: controller.signal })
      .then(({ data }) => {
        if (!controller.signal.aborted && data.plan === "free") {
          setShowAds(true);
        }
      })
      .catch(() => {
        // Keep third-party scripts off the page until eligibility is known.
      });
    return () => controller.abort();
  }, []);

  if (!showAds) return null;
  return (
    <script
      async
      src="https://pagead2.googlesyndication.com/pagead/js/adsbygoogle.js?client=ca-pub-6748867170638544"
      crossOrigin="anonymous"
    />
  );
}
