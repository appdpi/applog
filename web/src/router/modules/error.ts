export default {
  path: "/error",
  redirect: "/error/404",
  meta: {
    icon: "ri/information-line",
    showLink: false,
    title: "异常页面",
    rank: 9
  },
  children: [
    {
      path: "/error/404",
      name: "404",
      component: () => import("@/views/error/404.vue"),
      meta: {
        title: "404",
        showLink: false
      }
    }
  ]
} satisfies RouteConfigsTable;
