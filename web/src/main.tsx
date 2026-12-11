import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import App from "./App";
import "./index.css";
import { useCarrelStore } from "./store/useCarrelStore";

if ("serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch(() => {
      // ignore SW registration failure in dev/http
    });
  });

  navigator.serviceWorker.addEventListener("message", (event) => {
    const data = event.data as { type?: string; hash?: string; sessionId?: string } | null;
    if (data?.type === "carrel-open") {
      if (typeof data.hash === "string" && data.hash) {
        useCarrelStore.getState().handleFragment(data.hash);
      } else if (data.sessionId) {
        useCarrelStore.getState().selectSession(data.sessionId);
      }
    }
  });
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <App />
  </StrictMode>
);
