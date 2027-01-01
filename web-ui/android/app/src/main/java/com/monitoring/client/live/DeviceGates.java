package com.monitoring.client.live;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;

/**
 * 机型门控与多目云台通道判定，按原版 DeviceUtil 的具体集合移植。
 * 证据：/tmp/ptz-research/DeviceUtil.java（isXc00Double 等 7 个多目函数、shouldHindPtz、isMagicCamera、isTelecontrolCar）。
 * 未知 / 空 devType 一律返回 false（保持现状，不隐藏、不禁上下）。
 */
final class DeviceGates {
    // 原版 LiveViewModel.ptz()/isHavePtz() 的 7 个多目判定集合：ptzInfoList[0].ptzChn[nowChannel] 取云台通道。
    private static final Set<String> MULTI_LENS_PTZ = new HashSet<>(Arrays.asList(
            // isXc00Double
            "75", "76", "77", "78", "79", "80", "105", "106", "140", "141", "146", "147",
            "165", "185", "186", "205", "206", "212", "213", "223", "224", "247",
            // isXc00FakeFour
            "117", "118", "127", "128", "216", "217",
            // isXc00RealThree（含 107..112 混淆常量 107/108/109/110/111/112）
            "91", "92", "93", "94", "95", "96", "107", "108", "109", "110", "111", "112",
            "113", "114", "115", "116", "136", "137", "138", "139", "142", "143", "144", "145",
            // isXc00FakeFive
            "119", "120", "121", "122", "123", "124", "129", "130", "131", "132", "133", "134",
            "169", "170", "171", "172", "175", "176", "177", "178",
            // isXc00FakeThree
            "89", "90", "125", "126", "166", "167", "168", "173", "174", "214", "215",
            // isXc003FakeFour / is3FakeFour
            "200", "233"
    ));

    // DeviceUtil.shouldHindPtz：隐藏云台入口。
    private static final Set<String> HIDE_PTZ = new HashSet<>(Arrays.asList(
            "19", "18", "25", "26", "45", "47", "62", "63", "66", "67", "73", "74",
            "187", "188", "189", "190", "191", "205", "206", "219", "220", "225", "226",
            "243", "244", "245"
    ));

    // DeviceUtil.isMagicCamera：上/下方向不可用，保留左右。
    private static final Set<String> MAGIC_CAMERA = new HashSet<>(Arrays.asList(
            "135", "148", "198", "199", "218"
    ));

    // DeviceUtil.isTelecontrolCar：隐藏云台入口（车载专用按钮不做）。
    private static final Set<String> TELECONTROL_CAR = new HashSet<>(Arrays.asList(
            "41", "43", "60", "61", "219", "220"
    ));

    // DeviceUtil.isFakeThree：假三目（三画面但只有两路真实码流，第 3 画面镜像 CH5）。
    private static final Set<String> FAKE_THREE = new HashSet<>(Arrays.asList(
            "28", "29", "30", "32", "87", "88"
    ));

    private DeviceGates() {}

    static boolean isFakeThree(String devType) {
        return devType != null && FAKE_THREE.contains(devType);
    }

    static boolean multiLensPtz(String devType) {
        return devType != null && MULTI_LENS_PTZ.contains(devType);
    }

    static boolean shouldHindPtz(String devType) {
        return devType != null && HIDE_PTZ.contains(devType);
    }

    static boolean isMagicCamera(String devType) {
        return devType != null && MAGIC_CAMERA.contains(devType);
    }

    static boolean isTelecontrolCar(String devType) {
        return devType != null && TELECONTROL_CAR.contains(devType);
    }
}
