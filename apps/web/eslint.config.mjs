import coreWebVitals from "eslint-config-next/core-web-vitals";
import nextTypescript from "eslint-config-next/typescript";

const eslintConfig = [
  {
    ignores: [".next/**", "out/**", "next-env.d.ts", "node_modules/**"],
  },
  ...coreWebVitals,
  ...nextTypescript,
  {
    rules: {
      // Emojis are never icons in this product (visual red line).
      "no-restricted-syntax": [
        "error",
        {
          selector:
            "Literal[value=/[\\u{1F300}-\\u{1FAFF}\\u{2600}-\\u{27BF}\\u{1F900}-\\u{1F9FF}]/u]",
          message: "Emoji are forbidden as icons; use lucide-react.",
        },
      ],
    },
  },
];

export default eslintConfig;
