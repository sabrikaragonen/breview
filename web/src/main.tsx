import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { ReactFlowProvider } from "@xyflow/react";
import App from "./App";
import "./styles.css";
import "./styles/ai.css";
import "./styles/columns.css";
import "./styles/review.css";
import "./styles/rendered.css";
import "./styles/validation.css";
import "./styles/since.css";
import "./styles/update.css";
import "./styles/auth.css";

const root = document.getElementById("root");
if (!root) throw new Error("missing #root");
createRoot(root).render(
  <StrictMode>
    <ReactFlowProvider>
      <App />
    </ReactFlowProvider>
  </StrictMode>,
);
