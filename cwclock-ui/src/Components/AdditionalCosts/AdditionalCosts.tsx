import React, { useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { FaRegEdit } from "react-icons/fa";
import { MdDeleteForever } from "react-icons/md";
import { useI18n } from "../../i18n/I18nContext";
import Spinner from "../spinner/Spinner";
import EmptyState from "../common/EmptyState";
import NeedOrganizationEmptyState from "../common/NeedOrganizationEmptyState";
import Button from "../common/Button";
import Tooltip from "../common/Tooltip";
import ConfirmModal from "../common/ConfirmModal";
import { listClientsApi } from "../../Redux/Clients/Client.actions";
import {
  listAdditionalCostsApi,
  createAdditionalCostApi,
  updateAdditionalCostApi,
  deleteAdditionalCostApi,
} from "../../Redux/AdditionalCosts/AdditionalCost.actions";
import { isAdminOrOwner as computeIsAdminOrOwner } from "../common/permissions";
import styles from "./Styles/AdditionalCosts.module.css";
import AdditionalCostModal from "./AdditionalCostModal";

const formatAmount = (value) => {
  const n = Number(value);
  return isNaN(n) ? String(value) : n.toFixed(2);
};

const AdditionalCostRow = ({ cost, clientName, orgId, token, onDelete, onEdit }: any) => {
  const { t } = useI18n();
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const dispatch = useDispatch<any>();

  const handleDelete = async () => {
    setShowDeleteConfirm(false);
    try {
      await dispatch(deleteAdditionalCostApi(orgId, cost.id, token));
      onDelete();
    } catch (e) {
      // error toast already shown by deleteAdditionalCostApi
    }
  };

  return (
    <>
      <li className={`cw-list-item ${styles.costRow}`}>
        <div className={styles.costDay}>{cost.day}</div>
        <div className={styles.costClient}>{clientName || cost.clientId}</div>
        <div className={styles.costLabel}>{cost.label}</div>
        <div className={styles.costAmount}>{formatAmount(cost.amountHT)}</div>
        <div className={styles.costActions}>
          <Tooltip label={t("common.edit")} position="bottom">
            <button className={styles.actionBtn} onClick={() => onEdit(cost)} title={t("common.edit")}>
              <FaRegEdit />
            </button>
          </Tooltip>
          <Tooltip label={t("common.delete")} position="bottom">
            <button className={styles.actionBtn} onClick={() => setShowDeleteConfirm(true)} title={t("common.delete")}>
              <MdDeleteForever />
            </button>
          </Tooltip>
        </div>
      </li>
      <ConfirmModal
        show={showDeleteConfirm}
        title={t("additionalCosts.deleteConfirmTitle")}
        message={t("additionalCosts.deleteConfirmMessage", { label: cost.label })}
        onConfirm={handleDelete}
        onCancel={() => setShowDeleteConfirm(false)}
      />
    </>
  );
};

const AdditionalCosts = () => {
  const { t } = useI18n();
  const dispatch = useDispatch<any>();
  const { user } = useSelector((state: any) => state.auth);
  const { currentOrgId, members } = useSelector((state: any) => state.organizations);
  const { clients } = useSelector((state: any) => state.clients);
  const { additionalCosts, isLoading } = useSelector((state: any) => state.additionalCosts);
  const isAdminOrOwner = computeIsAdminOrOwner(user, members);
  const [showModal, setShowModal] = useState(false);
  const [editingCost, setEditingCost] = useState(null);

  useEffect(() => {
    if (user.token && currentOrgId && isAdminOrOwner) {
      dispatch(listAdditionalCostsApi(currentOrgId, user.token));
      dispatch(listClientsApi(currentOrgId, user.token));
    }
  }, [user.token, currentOrgId, isAdminOrOwner, dispatch]);

  if (!isAdminOrOwner) {
    return (
      <div className={styles.container}>
        <NeedOrganizationEmptyState body={t("additionalCosts.needAdminAccess")} />
      </div>
    );
  }

  if (!currentOrgId) {
    return (
      <div className={styles.container}>
        <NeedOrganizationEmptyState body={t("additionalCosts.needOrganization")} />
      </div>
    );
  }

  if (isLoading) {
    return (
      <div className={styles.container}>
        <Spinner />
      </div>
    );
  }

  const clientNameById = (id) => {
    const match = clients.find((c) => c.id === id);
    return match ? match.name : "";
  };

  const handleCreate = async (costData) => {
    try {
      await dispatch(createAdditionalCostApi(currentOrgId, costData, user.token));
      setShowModal(false);
    } catch (e) {
      // error toast already shown by createAdditionalCostApi
    }
  };

  const handleUpdate = async (costData) => {
    try {
      await dispatch(updateAdditionalCostApi(currentOrgId, editingCost.id, costData, user.token));
      setShowModal(false);
      setEditingCost(null);
    } catch (e) {
      // error toast already shown by updateAdditionalCostApi
    }
  };

  const handleEdit = (cost) => {
    setEditingCost(cost);
    setShowModal(true);
  };

  const handleCloseModal = () => {
    setShowModal(false);
    setEditingCost(null);
  };

  const openCreateModal = () => {
    setEditingCost(null);
    setShowModal(true);
  };

  return (
    <div className={styles.container}>
      <div className={styles.header}>
        <h2>{t("additionalCosts.title")}</h2>
        {additionalCosts.length > 0 && (
          <Button onClick={openCreateModal} className={styles.createBtn}>
            {t("additionalCosts.create")}
          </Button>
        )}
      </div>

      {additionalCosts.length === 0 ? (
        <EmptyState
          icon="💸"
          title={t("additionalCosts.emptyTitle")}
          body={t("additionalCosts.emptyBody")}
          action={<Button onClick={openCreateModal}>{t("additionalCosts.create")}</Button>}
        />
      ) : (
        <ul className={styles.costsList}>
          <li className={`${styles.costRow} ${styles.costHeaderRow}`}>
            <div>{t("additionalCosts.day")}</div>
            <div>{t("additionalCosts.client")}</div>
            <div>{t("additionalCosts.label")}</div>
            <div>{t("additionalCosts.amountHT")}</div>
            <div />
          </li>
          {additionalCosts.map((cost) => (
            <AdditionalCostRow
              key={cost.id}
              cost={cost}
              clientName={clientNameById(cost.clientId)}
              orgId={currentOrgId}
              token={user.token}
              onDelete={() => {
                dispatch(listAdditionalCostsApi(currentOrgId, user.token));
              }}
              onEdit={handleEdit}
            />
          ))}
        </ul>
      )}

      <AdditionalCostModal
        show={showModal}
        cost={editingCost}
        onSave={editingCost ? handleUpdate : handleCreate}
        onClose={handleCloseModal}
      />
    </div>
  );
};

export default AdditionalCosts;
