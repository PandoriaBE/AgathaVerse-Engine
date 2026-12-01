package response

import (
	"github.com/gin-gonic/gin"
	"micro_anime/internal/platform/apperror"
)

type Response struct {
	ResponseCode    apperror.Code `json:"responseCode"`
	ResponseMessage string        `json:"responseMessage"`
	ResponseData    any           `json:"responseData"`
}

func Success(c *gin.Context, data any)        { write(c, apperror.Lookup(apperror.Success), data) }
func Fail(c *gin.Context, code apperror.Code) { Error(c, apperror.New(code, nil)) }
func Error(c *gin.Context, err error) {
	if err != nil {
		_ = c.Error(err)
	}
	write(c, apperror.Map(err), nil)
	c.Abort()
}
func write(c *gin.Context, entry apperror.Entry, data any) {
	c.Set("responseCode", string(entry.Code))
	c.JSON(entry.HTTPStatus, Response{entry.Code, entry.Message, data})
}
