import { Suspense } from "react";
import App from "@/components/App";
import TopBar from "@/components/TopBar";

// The app reads its settings from the URL (useSearchParams), which needs a Suspense boundary
// for the static export: the shell below is what the exported HTML contains.
export default function Page() {
  return (
    <Suspense
      fallback={
        <>
          <TopBar status={{ text: "not connected", cls: "" }} />
          <main />
        </>
      }
    >
      <App />
    </Suspense>
  );
}
