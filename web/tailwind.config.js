/** @type {import('tailwindcss').Config} */

// 颜色全部走 CSS 变量，定义在 src/style.css 的 :root。
// 变量存 RGB 三元组，配合 <alpha-value> 让 bg-card/95 这类透明度修饰符可用。
const token = (name) => `rgb(var(--${name}) / <alpha-value>)`

export default {
  content: ['./index.html', './src/**/*.{vue,js}'],
  theme: {
    extend: {
      colors: {
        canvas: token('canvas'),
        card: token('card'),
        line: token('line'),
        brand: {
          DEFAULT: token('brand'),
          light: token('brand-light'),
          dark: token('brand-dark'),
        },
        warn: {
          DEFAULT: token('warn'),
          light: token('warn-light'),
        },
        star: token('star'),
        inverse: token('inverse'),
        'on-inverse': token('on-inverse'),
        // 接管默认 slate，深色模式只需覆盖变量值
        slate: {
          50: token('slate-50'),
          100: token('slate-100'),
          200: token('slate-200'),
          300: token('slate-300'),
          400: token('slate-400'),
          500: token('slate-500'),
          600: token('slate-600'),
          700: token('slate-700'),
          800: token('slate-800'),
          900: token('slate-900'),
          950: token('slate-950'),
        },
      },
      // 字号刻度：九档，覆盖 Tailwind 默认值。
      // 项目里原本没有任何地方使用语义字号类，因此重定义是安全的。
      fontSize: {
        '2xs': '10px',
        xs: '11px',
        sm: '12px',
        base: '13px',
        md: '14px',
        lg: '16px',
        xl: '20px',
        '2xl': '22px',
        '3xl': '26px',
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
