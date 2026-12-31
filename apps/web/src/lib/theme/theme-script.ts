/**
 * 首帧防闪烁内联脚本（docs/DESIGN.md §2：主题三态 + localStorage 持久化）。
 * 必须在 <body> 首个节点同步执行，先于任何绘制。
 */
export const THEME_STORAGE_KEY = "scenery-theme";

export const themeScript = `(function(){try{var k="${THEME_STORAGE_KEY}";var t=localStorage.getItem(k);if(t!=="light"&&t!=="dark"&&t!=="system"){t="system"}var dark=t==="dark"||(t==="system"&&window.matchMedia("(prefers-color-scheme: dark)").matches);var el=document.documentElement;el.classList.toggle("dark",dark);el.style.colorScheme=dark?"dark":"light"}catch(e){}})();`;
