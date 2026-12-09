export default {
  extends: ['@commitlint/config-conventional'],
  rules: {
    'header-breaking-change': [0],
    'body-max-line-length': [1, 'always', 110],
  },
};