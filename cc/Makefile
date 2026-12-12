# 控制中心开关模块独立编译工程。
#
# 为什么不放在根 Makefile 里：SpringBoard 是 arm64e 进程，模块必须含
# arm64e(ABI v2, cpusubtype 0x80000002) 分片才能被加载，而 ABI v2 目标文件
# 需要 clang>=12（Apple fork）才能生成。App/小组件仍用默认工具链编 arm64，
# 这里改用备用工具链（见 scripts/setup_cc_toolchain.sh）单独编 fat bundle。
export THEOS_PACKAGE_SCHEME = rootless
TARGET := iphone:clang:16.5:15.0
ARCHS := arm64 arm64e

include $(THEOS)/makefiles/common.mk

BUNDLE_NAME = SingBoxJBCCModule

SingBoxJBCCModule_FILES = \
	SingBoxJBCCModule.m \
	SingBoxJBCCMenuViewController.m \
	SBCCDaemonClient.m
SingBoxJBCCModule_FRAMEWORKS = UIKit Foundation
SingBoxJBCCModule_PRIVATE_FRAMEWORKS = ControlCenterUIKit
SingBoxJBCCModule_CFLAGS = -fobjc-arc -Wall -Wno-deprecated-declarations
SingBoxJBCCModule_INSTALL_PATH = /Library/ControlCenter/Bundles
SingBoxJBCCModule_RESOURCE_DIRS = Resources

include $(THEOS_MAKE_PATH)/bundle.mk
