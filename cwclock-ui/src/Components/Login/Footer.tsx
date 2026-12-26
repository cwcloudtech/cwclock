import React from 'react';
import { Link } from 'react-router-dom';
import styles from './Styles/Form.module.css';
import { useI18n } from '../../i18n/I18nContext';


const Footer = ({margin}: any) => {
  const REPO_URL = process.env.REACT_APP_REPOURL;
  const CWCLOUD_URL = process.env.REACT_APP_CWCLOUD_URL;
  const { t, locale } = useI18n();
  const DOC_URL = process.env[`REACT_APP_${locale.toUpperCase()}_DOCURL`] || process.env.REACT_APP_EN_DOCURL;

  return (
    <div>
    <div className={styles.footer} style={{marginTop:margin}}>
        <p>
          {t('auth.openSourceBy')}<a href={CWCLOUD_URL} target='_blank' rel='noreferrer'>{t('auth.cwcloudLinkLabel')}</a>
          {t('auth.openSourceSuffix')} <a href={REPO_URL} target='_blank' rel='noreferrer'>{t('auth.here')}</a>
          {t('auth.documentationAvailable')} <a href={DOC_URL} target='_blank' rel='noreferrer'>{t('auth.here')}</a>.
        </p>
        <p>
          <Link to='/contact'>{t('contact.title')}</Link>
        </p>
    </div>
    </div>
  )
}

export default Footer;
