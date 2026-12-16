import "./app.css";

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";

import { App } from "./app";
import { parsePageData } from "./page-data";

const dataElement = document.querySelector("#erv-data");
const rootElement = document.querySelector("#root");
if (dataElement === null || rootElement === null) {
  throw new Error("erv: #erv-data or #root is missing");
}

createRoot(rootElement).render(
  <StrictMode>
    <App data={parsePageData(dataElement.textContent)} />
  </StrictMode>,
);
