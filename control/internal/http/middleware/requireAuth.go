package middleware

import (
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/baelthebard42/Hulaak/control/internal/utils"
	"github.com/golang-jwt/jwt/v5"
)

func RequireAuth(next http.Handler) http.Handler {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		//fmt.Println("Executing the middleware with request data ", r)

		tokenString, err := r.Cookie("access_token")

		if err != nil {
			log.Println(err)
			http.Error(w, "Make sure you are logged in before sending events. or, Cookie value missing or added incorrectly. The key should be access_token", http.StatusBadRequest)
			return
		}

		token, err := jwt.Parse(tokenString.Value, func(t *jwt.Token) (interface{}, error) {

			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
				return nil, jwt.ErrSignatureInvalid
			}
			key := os.Getenv("JWT_SECRET")
			if key == "" {
				return nil, errors.New("JWT_SECRET is not set")
			}
			return []byte(key), nil
		})

		if err != nil {
			log.Println(err)

			http.Error(w, "Token could not be parsed", http.StatusBadRequest)
			return
		}

		claims, ok := token.Claims.(jwt.MapClaims)

		if !ok {
			http.Error(w, "invalid token claims", http.StatusUnauthorized)
			return
		}

		exp, ok := claims["exp"].(float64)
		if !ok {
			http.Error(w, "invalid token claims", http.StatusUnauthorized)
			return
		}
		if float64(time.Now().Unix()) > exp {

			http.Error(w, "Token is expired. Please try again with new token", http.StatusBadRequest)
			return

		}
		userID, ok := claims["sub"].(string)
		if !ok || userID == "" {
			http.Error(w, "invalid token claims", http.StatusUnauthorized)
			return
		}

		ctx := utils.WithUserID(r.Context(), userID)

		next.ServeHTTP(w, r.WithContext(ctx))

	})

}
