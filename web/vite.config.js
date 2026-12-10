// SPDX-License-Identifier: MIT
// Copyright (c) 2026 Dedy Setiawan
import{defineConfig}from"vite";import react from"@vitejs/plugin-react";export default defineConfig({plugins:[react()],server:{proxy:{"/api":"http://localhost:8080"}}});
