/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js}'],
  theme: {
    extend: {
      colors: {
        canvas: '#F7F8FA',
        card: '#FFFFFF',
        line: '#ECEEF2',
        brand: {
          DEFAULT: '#3B7A57',
          light: '#EBF5EF',
          dark: '#2C6244',
        },
        warn: {
          DEFAULT: '#B84A39',
          light: '#FDF0EC',
        },
        star: '#E5A93C',
      },
      borderRadius: {
        xl2: '1rem',
      },
      boxShadow: {
        sheet: '0 -8px 30px rgba(17, 24, 39, 0.10)',
        float: '0 8px 28px rgba(17, 24, 39, 0.14)',
      },
      maxWidth: {
        shell: '600px',
      },
    },
  },
  plugins: [],
}
