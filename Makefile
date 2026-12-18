THEOS_PACKAGE_SCHEME = rootless
TARGET := iphone:clang:latest:15.0
ARCHS := arm64

include $(THEOS)/makefiles/common.mk

APPLICATION_NAME = SingBoxJB

SingBoxJB_FILES = \
	app/main.m \
	app/SBModels.m \
	app/SBQRCodeEncoder.m \
	app/third_party/qrcodegen/qrcodegen.c \
	app/SBNodeFormModels.m \
	app/SBNodeFormSchema.m \
	app/SBNodeFormCells.m \
	app/SBNodeFormViewController.m \
	app/SBProtocolPickerViewController.m \
	app/SBFormOptionPickerViewController.m \
	app/SBAppDelegate.m \
	app/SBDaemonClient.m \
	app/SBVPNDetector.m \
	app/SBQRScannerViewController.m \
	app/SBRoutingViewController.m \
	app/SBNodesViewController.m \
	app/SBNodeShareViewController.m \
	app/SBConnectionsViewController.m \
	app/SBSubscriptionsViewController.m \
	app/SBConfigViewController.m \
	app/SBSettingsViewController.m \
	app/SBMainViewController.m

SingBoxJB_FRAMEWORKS = UIKit Foundation CFNetwork NetworkExtension AVFoundation CoreImage PhotosUI
SingBoxJB_CFLAGS = -fobjc-arc -Iapp -Wall
SingBoxJB_CODESIGN_FLAGS = -Sentitlements/app.plist

include $(THEOS_MAKE_PATH)/application.mk

APPEX_NAME = SingBoxJBWidget

SingBoxJBWidget_FILES = \
	app/widget/SingBoxJBWidgetViewController.m \
	app/widget/SBWidgetDaemonClient.m
SingBoxJBWidget_FRAMEWORKS = UIKit Foundation NotificationCenter
SingBoxJBWidget_CFLAGS = -fobjc-arc -Iapp -Iapp/widget -Wall -Wno-deprecated-declarations
SingBoxJBWidget_INSTALL_PATH = /Applications/SingBoxJB.app/PlugIns
SingBoxJBWidget_RESOURCE_DIRS = app/widget/Resources

include $(THEOS_MAKE_PATH)/appex.mk

# 控制中心开关模块不在本工程内编译：它必须带 arm64e(ABI v2) 分片，
# 由 cc/Makefile + scripts/setup_cc_toolchain.sh 单独构建，
# 再由 scripts/build_deb.sh 放进 layout/Library/ControlCenter/Bundles/。

before-package::
	@if [ -d "$(THEOS_STAGING_DIR)/DEBIAN" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN"; fi
	@if [ -f "$(THEOS_STAGING_DIR)/DEBIAN/postinst" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN/postinst"; fi
	@if [ -f "$(THEOS_STAGING_DIR)/DEBIAN/prerm" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN/prerm"; fi
