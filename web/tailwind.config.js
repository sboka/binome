/** @type {import('tailwindcss').Config} */
export default {
  content: [
    "./index.html",
    "./src/**/*.{vue,js,ts,jsx,tsx}",
  ],
  darkMode: 'class',
  theme: {
    extend: {
      colors: {
        moba: {
          dark: '#1e222b',
          darker: '#161920',
          sidebar: '#1a1d24',
          border: '#2e3440',
          accent: '#3b82f6',
          hover: '#282d37',
          active: '#2f3642'
        }
      }
    },
  },
  plugins: [],
}
