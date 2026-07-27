/// <reference types="vite/client" />

interface ImportMetaEnv {
  readonly VITE_G0LITELLAMA_ORIGIN?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
