import { createContext } from "react";
import type { PRRef } from "../types";

/** The PR being reviewed (null in local mode); used to scope /api/file calls. */
export const ReviewRefContext = createContext<PRRef | null>(null);
