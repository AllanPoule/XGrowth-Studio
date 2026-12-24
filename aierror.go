package main

// Erreurs montrées à l'utilisateur. Le message d'un fournisseur peut contenir un
// secret, un chemin ou le texte d'un post. Pour l'IA, il ne sort jamais : ni à
// l'écran, ni dans la réponse de l'API, ni au journal. Pour X, c'est le cas des
// lectures passées par xReadError (veille, recherche d'une campagne, Répondre et
// Citer) ; d'autres chemins X montrent encore l'erreur brute. Une phrase fixe
// remplace le message ; la cause d'un échec de l'IA reste reconnaissable par
// errors.Is.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// ownError : message écrit par le studio, sans rien du fournisseur, à montrer
// tel quel.
type ownError struct{ error }

func (e ownError) Unwrap() error { return e.error }

// reworded : notre phrase à la place d'un message, la cause restant
// reconnaissable par errors.Is et errors.As.
type reworded struct {
	msg   string
	cause error
}

func (e reworded) Error() string { return e.msg }
func (e reworded) Unwrap() error { return e.cause }

// aiFailure : échec d'un fournisseur d'IA dont la cause est reconnue. advice est
// notre phrase, la seule montrée.
type aiFailure struct {
	error
	advice string
}

func (e aiFailure) Unwrap() error { return e.error }

const (
	aiAuth        = "L'IA refuse la connexion : vous n'êtes pas connecté, ou la clé n'est pas valide. Reconnectez votre IA ou vérifiez la clé, puis réessayez."
	aiForbidden   = "Accès refusé par l'IA : ce compte ou cette clé n'a pas le droit de faire la demande. Vérifiez ses droits et le modèle choisi."
	aiSpend       = "Quota ou dépense : votre compte IA a atteint un plafond ou n'a plus de crédit. Vérifiez la facturation de votre IA."
	aiRateLimit   = "Trop de demandes envoyées à l'IA. Réessayez dans quelques minutes."
	aiUnavailable = "L'IA est surchargée ou indisponible. Réessayez dans quelques minutes."
	aiNoModel     = "Modèle introuvable : corrigez le champ Modèle dans Réglages, ou videz-le."
	aiBadRequest  = "L'IA a refusé la demande (HTTP 400) sans dire pourquoi de façon reconnue : plafond de dépense atteint, ou demande non acceptée (modèle, réglage). Vérifiez votre dépense et le modèle choisi."

	aiUnknown = "L'appel à l'IA a échoué. Vérifiez la connexion et le quota de votre IA (Réglages, bouton « Tester »), puis réessayez."
	// aiUnknownTest : la même, pour le bouton « Tester » lui-même.
	aiUnknownTest = "L'appel à l'IA a échoué, sans cause reconnue. Vérifiez que votre IA est connectée et que son quota n'est pas atteint, puis réessayez."
)

// aiAdvice choisit la phrase d'un échec d'après le code HTTP, et le type ou le
// code d'erreur du fournisseur, jamais d'après son message. Vide si la cause
// n'est pas reconnue.
func aiAdvice(status int, errorType, code string) string {
	// les codes d'abord : un plafond de dépense arrive en 400, 402 ou 429
	switch anthropic.ErrorCode(code) {
	case anthropic.ErrorCodeContractSpendLimitReached, anthropic.ErrorCodeEnforcedSpendLimitReached,
		anthropic.ErrorCodeLinkedOrganizationSpendLimitReached, anthropic.ErrorCodeLinkedOrganizationBillingUnavailable:
		return aiSpend
	case anthropic.ErrorCodeOrganizationOnHold:
		return aiForbidden
	}
	switch errorType {
	case "authentication_error":
		return aiAuth
	case "permission_error":
		return aiForbidden
	case "billing_error":
		return aiSpend
	case "rate_limit_error":
		return aiRateLimit
	case "overloaded_error", "api_error", "timeout_error":
		return aiUnavailable
	case "not_found_error":
		return aiNoModel
	}
	switch status {
	case http.StatusBadRequest:
		return aiBadRequest
	case http.StatusUnauthorized:
		return aiAuth
	case http.StatusPaymentRequired:
		return aiSpend
	case http.StatusForbidden:
		return aiForbidden
	case http.StatusNotFound:
		return aiNoModel
	case http.StatusTooManyRequests:
		return aiRateLimit
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, 529:
		return aiUnavailable
	}
	return ""
}

type aiError struct{ cause error }

func (e aiError) Unwrap() error { return e.cause }

func (e aiError) Error() string {
	var known aiFailure
	switch {
	case errors.Is(e.cause, errAIAnswered):
		return "L'IA a répondu, mais sa réponse est inutilisable (refus, réponse coupée ou illisible). Réessayez ; si cela se répète, changez de modèle dans Réglages."
	case errors.As(e.cause, &known) && known.advice != "":
		return known.advice
	case errors.Is(e.cause, context.DeadlineExceeded):
		return "L'IA n'a pas répondu à temps. Réessayez dans quelques minutes."
	case errors.Is(e.cause, context.Canceled):
		return "La demande à l'IA a été interrompue. Relancez-la."
	default:
		return aiUnknown
	}
}

// safeAIError remplace l'erreur d'un appel IA par une phrase fixe. Un message du
// studio est rendu seul : ce qui l'entoure peut venir du fournisseur.
func safeAIError(err error) error {
	if err == nil {
		return nil
	}
	var own ownError
	if errors.As(err, &own) {
		return own
	}
	return aiError{err}
}

var xErrorCodeRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)

// agentxError : erreur rendue par agentx. Son message reste disponible pour le
// reste du studio ; seul le code est montré après une lecture.
type agentxError struct{ sub, message, code string }

func (e *agentxError) Error() string {
	return fmt.Sprintf("agentx %s : %s (%s)", e.sub, e.message, e.code)
}

// xReadError décrit l'échec d'une lecture sur X : une catégorie et au plus un
// code, jamais le corps de la réponse ni la sortie d'une commande.
func xReadError(err error) string {
	const advice = " : vérifiez la connexion du compte (Réglages, bouton « Vérifier la connexion »), puis réessayez"
	var own ownError
	var api *xapiHTTPError
	var ax *agentxError
	switch {
	case errors.As(err, &own):
		return own.Error()
	case errors.As(err, &api):
		return fmt.Sprintf("lecture sur X refusée (HTTP %d)%s", api.status, advice)
	case errors.As(err, &ax) && xErrorCodeRe.MatchString(ax.code):
		return fmt.Sprintf("lecture sur X impossible (%s)%s", ax.code, advice)
	case errors.Is(err, context.DeadlineExceeded):
		return "lecture sur X impossible (délai dépassé) : réessayez dans quelques minutes"
	default:
		return "lecture sur X impossible" + advice
	}
}
