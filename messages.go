package aetherupload

import "strings"

var messages = map[string]map[string]string{
	"en": {
		"upload_error":            "Error: error occurs during upload",
		"invalid_resource_params": "Error: invalid resource parameters",
		"invalid_resource_size":   "Error: invalid resource size",
		"invalid_resource_type":   "Error: invalid resource type",
		"create_subfolder_fail":   "Error: fail to create subfolder",
		"invalid_operation":       "Error: operation is forbidden",
		"create_resource_fail":    "Error: fail to create resource",
		"write_resource_fail":     "Error: fail to write resource",
		"delete_resource_fail":    "Error: fail to delete resource",
		"rename_resource_fail":    "Error: fail to rename resource",
		"write_header_fail":       "Error: fail to write head resource",
		"read_header_fail":        "Error: fail to read head resource",
		"delete_header_fail":      "Error: fail to delete head resource",
		"missing_mimetype":        "Error: missing mime-type mapping",
	},
	"zh": {
		"upload_error":            "错误: 上传发生错误",
		"invalid_resource_params": "错误：缺少必要的文件参数",
		"invalid_resource_size":   "错误：无效的文件大小",
		"invalid_resource_type":   "错误：无效的文件类型",
		"create_subfolder_fail":   "错误：创建子文件夹失败",
		"invalid_operation":       "错误：非法操作",
		"create_resource_fail":    "错误：创建文件失败",
		"write_resource_fail":     "错误：写文件失败",
		"delete_resource_fail":    "错误：删除文件失败",
		"rename_resource_fail":    "错误：重命名文件失败",
		"write_header_fail":       "错误：写头文件失败",
		"read_header_fail":        "错误：读头文件失败",
		"delete_header_fail":      "错误：删除头文件失败",
		"missing_mimetype":        "错误：缺少此类文件的mime-type映射",
	},
}

func normalizeLocale(locale string) string {
	if strings.HasPrefix(strings.ToLower(locale), "zh") {
		return "zh"
	}
	return "en"
}

func translate(locale, key string) string {
	if m, ok := messages[normalizeLocale(locale)]; ok {
		if v, ok := m[key]; ok {
			return v
		}
	}
	if v, ok := messages["en"][key]; ok {
		return v
	}
	return key
}
