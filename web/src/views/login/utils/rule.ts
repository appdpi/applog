import { reactive } from "vue";
import type { FormRules } from "element-plus";

/**
 * 登录校验：密码规则由后端决定（当前契约为 admin/admin），
 * 前端只做非空与长度保护，避免模板示例规则误拦截合法密码。
 */
const loginRules = reactive<FormRules>({
  password: [
    {
      validator: (rule, value, callback) => {
        if (!value) {
          callback(new Error("请输入密码"));
        } else if (String(value).length > 64) {
          callback(new Error("密码长度不能超过 64 位"));
        } else {
          callback();
        }
      },
      trigger: "blur"
    }
  ]
});

export { loginRules };
