import packageJson from "../../package.json";

import { t } from "@/i18n";

const currentYear = new Date().getFullYear();

export const APP_CONFIG = {
  name: "M-GEAR",
  version: packageJson.version,
  copyright: `© ${currentYear}, M-GEAR.`,
  meta: {
    title: t("M-GEAR — Autonomous Penetration Testing Console"),
    description: t("Console for the LLM-driven autonomous penetration testing system"),
  },
};
