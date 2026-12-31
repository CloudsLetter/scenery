import { QueryClient } from "@tanstack/react-query";

/**
 * 模块级 QueryClient：供组件树（Providers）与非组件代码
 * （上传队列 store 成功后失效列表查询）共用。
 */
export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
});
