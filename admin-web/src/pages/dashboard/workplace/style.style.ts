import { createStyles } from 'antd-style';

const useStyles = createStyles(({ token }) => {
  return {
    topStatusBar: {
      background: token.colorBgContainer,
      border: `1px solid ${token.colorBorderSecondary}`,
      borderRadius: 12,
      padding: '12px 18px',
    },
    ringCard: {
      height: '100%',
      borderRadius: 12,
      '.ant-pro-card-body': {
        height: '100%',
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
        padding: '16px 18px',
      },
    },
    overviewTile: {
      height: '100%',
      borderRadius: 12,
      cursor: 'pointer',
      transition: 'border-color 0.2s ease, box-shadow 0.2s ease',
      '&:hover': {
        borderColor: token.colorPrimaryBorderHover,
        boxShadow: token.boxShadowTertiary,
      },
      '.ant-card-body': {
        padding: '14px 18px',
      },
    },
    stretchCol: {
      display: 'flex',
    },
    stretchCard: {
      width: '100%',
      height: '100%',
      borderRadius: 12,
      display: 'flex',
      flexDirection: 'column',
      '.ant-card-body': {
        flex: 1,
        display: 'flex',
        flexDirection: 'column',
        justifyContent: 'space-between',
      },
    },
    chartMetricBox: {
      background: token.colorFillTertiary,
      border: `1px solid ${token.colorBorderSecondary}`,
      borderRadius: 8,
      padding: '8px 12px',
    },
    serviceRow: {
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'space-between',
      padding: '8px 10px',
      borderRadius: 8,
      background: token.colorFillTertiary,
      border: `1px solid ${token.colorBorderSecondary}`,
    },
    logRow: {
      display: 'flex',
      alignItems: 'flex-start',
      justifyContent: 'space-between',
      gap: 10,
      padding: '9px 0',
      borderBottom: `1px dashed ${token.colorBorderSecondary}`,
      '&:last-child': {
        borderBottom: 'none',
        paddingBottom: 0,
      },
    },
  };
});

export default useStyles;
